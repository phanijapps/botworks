#requires -Version 5.1
<#
.SYNOPSIS
Download and install a published Botworks Windows x64 release.
.PARAMETER RepositoryUrl
Public GitHub repository URL containing a Botworks release.
.PARAMETER Version
Release tag. Defaults to the latest published release.
.PARAMETER PackageFile
Use a local release ZIP and its adjacent .sha256 file (for offline/CI use).
.PARAMETER InstallDir
Per-user installation directory.
.PARAMETER MsysRoot
MSYS2 installation directory, providing the Bash runtime for agents.
.PARAMETER SkipEmbeddings
Defer the optional local embedding model download.
#>
param(
    [string]$RepositoryUrl = 'https://github.com/phanijapps/karta',
    [string]$Version = 'latest',
    [string]$PackageFile,
    [string]$InstallDir = (Join-Path $env:LOCALAPPDATA 'Programs\Botworks'),
    [string]$MsysRoot = 'C:\msys64',
    [switch]$SkipEmbeddings
)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Invoke-Native {
    param([string]$Command, [string[]]$Arguments)
    & $Command @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Command failed (exit $LASTEXITCODE)." }
}
function Refresh-Path {
    $machinePath = [Environment]::GetEnvironmentVariable('Path', 'Machine')
    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $env:Path = "$env:Path;$machinePath;$userPath"
}
function Install-Package {
    param([string]$Id)
    if (-not (Get-Command winget.exe -ErrorAction SilentlyContinue)) {
        throw "Install $Id manually or install Windows App Installer (winget), then rerun."
    }
    Invoke-Native winget.exe @('install', '--id', $Id, '--exact', '--source', 'winget',
        '--accept-package-agreements', '--accept-source-agreements')
    Refresh-Path
}
if ($env:OS -ne 'Windows_NT') { throw 'Run this installer on Windows.' }
if ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture -ne [System.Runtime.InteropServices.Architecture]::X64) {
    throw 'This installer currently supports Windows x64.'
}
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
$InstallDir = [IO.Path]::GetFullPath($InstallDir)
$parent = Split-Path -Parent $InstallDir
New-Item -ItemType Directory -Path $parent -Force | Out-Null
if (Test-Path $InstallDir) {
    if ((Get-Item -LiteralPath $InstallDir).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Installation target must not be a junction or symlink.' }
    if (-not (Test-Path (Join-Path $InstallDir '.botworks-install'))) {
        throw "Existing installation directory is not owned by this installer: $InstallDir"
    }
    $running = Get-Process -Name karta,agent-jk -ErrorAction SilentlyContinue | Where-Object {
        $_.Path -and $_.Path.StartsWith("$InstallDir\", [StringComparison]::OrdinalIgnoreCase)
    }
    if ($running) { throw 'Close the installed Botworks application before updating it.' }
}
$stage = Join-Path $parent ('.botworks-install-' + [Guid]::NewGuid().ToString('N'))
$bin = Join-Path $stage 'app'
$backup = Join-Path $stage 'previous'
New-Item -ItemType Directory -Path $bin -Force | Out-Null
try {
    $archiveName = 'Botworks-windows-x64.zip'
    if ($PackageFile) {
        $archive = (Resolve-Path -LiteralPath $PackageFile).Path
        $checksum = "$archive.sha256"
    } else {
        # Resolve a single published release before retrieving its two assets.
        if ($RepositoryUrl -notmatch '^https://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$') {
            throw 'RepositoryUrl must be an HTTPS GitHub repository URL.'
        }
        $slug = "$($Matches[1])/$($Matches[2])"
        $ref = if ($Version -eq 'latest') { 'latest' } else { 'tags/' + [Uri]::EscapeDataString($Version) }
        $release = Invoke-RestMethod -Uri "https://api.github.com/repos/$slug/releases/$ref" -Headers @{ 'User-Agent' = 'Botworks-installer' }
        if ($release.draft) { throw 'The requested release is a draft.' }
        $base = "https://github.com/$slug/releases/download/" + [Uri]::EscapeDataString($release.tag_name)
        $archive = Join-Path $stage $archiveName
        $checksum = "$archive.sha256"
        Write-Host "Downloading Botworks $($release.tag_name)..."
        Invoke-WebRequest -UseBasicParsing -Uri "$base/$archiveName.sha256" -OutFile $checksum
        Invoke-WebRequest -UseBasicParsing -Uri "$base/$archiveName" -OutFile $archive
    }
    $expected = (Get-Content -LiteralPath $checksum -Raw).Trim()
    if ($expected -notmatch '^[a-fA-F0-9]{64}$' -or (Get-FileHash -Algorithm SHA256 -LiteralPath $archive).Hash -ne $expected) {
        throw 'Botworks release checksum mismatch.'
    }
    Expand-Archive -LiteralPath $archive -DestinationPath $bin -Force
    foreach ($required in 'karta.exe','agent-jk.exe','karta-bridge.exe','lbug_shared.dll','libssl-3-x64.dll','libcrypto-3-x64.dll','Botworks.ico') {
        if (-not (Test-Path -LiteralPath (Join-Path $bin $required) -PathType Leaf)) {
            throw "Incomplete Botworks package: $required"
        }
    }
    New-Item -ItemType File -Path (Join-Path $bin '.botworks-install') -Force | Out-Null
    # WebView2 and the runtime required by the pinned LadybugDB Windows build.
    $webViewId = '{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}'
    $webViewKeys = @(
        "HKLM:\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\$webViewId",
        "HKCU:\Software\Microsoft\EdgeUpdate\Clients\$webViewId"
    )
    $hasWebView = $false
    foreach ($key in $webViewKeys) {
        $version = Get-ItemPropertyValue -Path $key -Name pv -ErrorAction SilentlyContinue
        if ($version -and $version -ne '0.0.0.0') { $hasWebView = $true }
    }
    if (-not $hasWebView) { Install-Package 'Microsoft.EdgeWebView2Runtime' }
    if (-not (Test-Path "$env:windir\System32\msvcp140.dll") -or -not (Test-Path "$env:windir\System32\msvcp140_1.dll") -or -not (Test-Path "$env:windir\System32\vcruntime140_1.dll")) {
        Install-Package 'Microsoft.VCRedist.2015+.x64'
    }

    $MsysRoot = [IO.Path]::GetFullPath($MsysRoot)
    $bash = Join-Path $MsysRoot 'usr\bin\bash.exe'
    if (-not (Test-Path $bash)) { Install-Package 'MSYS2.MSYS2' }
    if (-not (Test-Path $bash)) { throw 'MSYS2 not found. Pass its installation directory to -MsysRoot.' }
    # The start-menu launcher supplies Bash for agent shell tools without
    # making a machine-wide PATH change.
    $bashPath = (Join-Path $MsysRoot 'usr\bin').Replace('%','%%')
    @"
@echo off
setlocal
set "PATH=$bashPath;%PATH%"
start "" "%~dp0karta.exe" %*
"@ | Set-Content -LiteralPath (Join-Path $bin 'Botworks.cmd') -Encoding ASCII

    # LadybugDB loads official extensions from its OS-profile cache. The
    # package contains the exact tree populated by the pinned engine at build
    # time. Check every existing file before adding any missing files.
    $sourceCache = Join-Path $bin 'third_party\ladybug-cache'
    $destinationCache = Join-Path $env:USERPROFILE '.lbdb\extension'
    if (-not (Test-Path -LiteralPath $sourceCache -PathType Container)) { throw 'The package is missing the LadybugDB extension cache.' }
    $cacheFiles = @(Get-ChildItem -LiteralPath $sourceCache -Recurse -File)
    foreach ($extension in 'libfts.lbug_extension','libvector.lbug_extension') {
        if (-not ($cacheFiles.Name -contains $extension)) { throw "The package is missing $extension." }
    }
    foreach ($file in $cacheFiles) {
        $relative = $file.FullName.Substring($sourceCache.Length + 1)
        $destination = Join-Path $destinationCache $relative
        if ((Test-Path -LiteralPath $destination) -and (Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash -ne (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash) {
            throw "The existing LadybugDB extension cache conflicts with this release: $destination"
        }
    }
    foreach ($file in $cacheFiles) {
        $relative = $file.FullName.Substring($sourceCache.Length + 1)
        $destination = Join-Path $destinationCache $relative
        if (-not (Test-Path -LiteralPath $destination)) {
            New-Item -ItemType Directory -Path (Split-Path -Parent $destination) -Force | Out-Null
            [IO.File]::Copy($file.FullName, $destination, $false)
        }
    }

    # Exercise the packaged daemon with only staged and OS runtime paths,
    # never the linker paths used during compilation.
    $previousPath = $env:Path
    $env:Path = "$bin;$env:windir\System32;$env:windir"
    try {
        Invoke-Native (Join-Path $bin 'agent-jk.exe') @('-h')
        $window = Start-Process -FilePath (Join-Path $bin 'karta.exe') -ArgumentList '-h' -Wait -PassThru
        if ($window.ExitCode -ne 0) { throw 'Desktop executable did not pass its startup check.' }
        $smokeHome = Join-Path $stage 'smoke-home'
        New-Item -ItemType Directory -Path $smokeHome -Force | Out-Null
        $listener = New-Object Net.Sockets.TcpListener([Net.IPAddress]::Loopback,0)
        $listener.Start()
        $port = ([Net.IPEndPoint]$listener.LocalEndpoint).Port
        $listener.Stop()
        $vault = (Join-Path $stage 'smoke-wards').Replace('\','/').Replace("'","''")
        "server:`n  address: '127.0.0.1:$port'`nwards:`n  vault_root: '$vault'`n" |
            Set-Content -LiteralPath (Join-Path $smokeHome 'config.yaml') -Encoding UTF8
        $ticket = [Guid]::NewGuid().ToString('N')
        $sha = [Security.Cryptography.SHA256]::Create()
        try {
            $proof = [BitConverter]::ToString($sha.ComputeHash([Text.Encoding]::UTF8.GetBytes($ticket))).Replace('-','').ToLowerInvariant()
        } finally { $sha.Dispose() }
        $info = New-Object Diagnostics.ProcessStartInfo
        $info.FileName = Join-Path $bin 'agent-jk.exe'
        $info.Arguments = "-home `"$smokeHome`""
        $info.WorkingDirectory = $bin
        $info.UseShellExecute = $false
        $info.CreateNoWindow = $true
        $info.RedirectStandardInput = $true
        $info.EnvironmentVariables['KARTA_DESKTOP_PARENT_PIPE'] = '1'
        $info.EnvironmentVariables['KARTA_DESKTOP_CONNECTOR_TICKET'] = $ticket
        $process = [Diagnostics.Process]::Start($info)
        try {
            $ready = $false
            for ($i=0; $i -lt 60; $i++) {
                $process.Refresh()
                if ($process.HasExited) { break }
                try {
                    $health = Invoke-WebRequest -UseBasicParsing -TimeoutSec 1 -Uri "http://127.0.0.1:$port/healthz"
                    $ui = Invoke-WebRequest -UseBasicParsing -TimeoutSec 1 -Uri "http://127.0.0.1:$port/"
                    if ($health.StatusCode -eq 200 -and $health.Headers['X-Karta-Desktop-Proof'] -eq $proof -and $ui.StatusCode -eq 200) { $ready=$true; break }
                } catch { }
                Start-Sleep -Seconds 1
            }
            if (-not $ready) {
                throw 'The packaged daemon failed its startup check.'
            }
            $process.StandardInput.Close()
            if (-not $process.WaitForExit(20000) -or $process.ExitCode -ne 0) { throw 'The smoke daemon did not shut down cleanly.' }
        } finally {
            $process.Refresh()
            if (-not $process.HasExited) { Stop-Process -Id $process.Id -Force; $process.WaitForExit() }
            $process.Dispose()
        }
        if (-not $SkipEmbeddings) { Invoke-Native (Join-Path $bin 'agent-jk.exe') @('--setup') }
    } finally { $env:Path = $previousPath }
    if (Test-Path $InstallDir) { Move-Item -LiteralPath $InstallDir -Destination $backup }
    try { Move-Item -LiteralPath $bin -Destination $InstallDir } catch {
        if (Test-Path $backup) { Move-Item -LiteralPath $backup -Destination $InstallDir }
        throw
    }

    $shell = New-Object -ComObject WScript.Shell
    $shortcut = $shell.CreateShortcut((Join-Path ([Environment]::GetFolderPath('Programs')) 'Botworks.lnk'))
    $shortcut.TargetPath = Join-Path $InstallDir 'Botworks.cmd'
    $shortcut.WorkingDirectory = $InstallDir
    $shortcut.IconLocation = (Join-Path $InstallDir 'Botworks.ico') + ',0'
    $shortcut.WindowStyle = 7
    $shortcut.Save()
    Write-Host "Installed Botworks at $InstallDir"
    Write-Host 'Launch Botworks from the Start menu.'
} finally {
    if ((Test-Path $backup) -and -not (Test-Path $InstallDir)) {
        Write-Warning "Previous installation retained at $backup after an unsuccessful replacement."
    } elseif (Test-Path $stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
}
