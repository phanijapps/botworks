#requires -Version 5.1
<#
.SYNOPSIS
Build a Botworks Windows x64 release ZIP and SHA256 checksum from source.
.PARAMETER OutputDir
Directory for the two release assets.
.PARAMETER MsysRoot
MSYS2 installation root for the build compiler.
#>
param(
    [string]$OutputDir = (Join-Path (Get-Location) 'dist'),
    [string]$MsysRoot = 'C:\msys64'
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
function Ensure-Command {
    param([string]$Name, [string]$Package)
    if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) { Install-Package $Package }
    if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) {
        throw "Could not find $Name after installation. Open a new PowerShell window and rerun."
    }
}

if ($env:OS -ne 'Windows_NT') { throw 'Run this installer on Windows.' }
$architecture = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
if ($architecture -ne 'AMD64') {
    throw 'This installer currently supports Windows x64.'
}
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
if (-not (Test-Path (Join-Path $repo 'agent-jk\go.mod')) -or -not (Test-Path (Join-Path $repo 'desktop\go.mod'))) {
    throw 'Run from a complete Botworks checkout.'
}
Ensure-Command 'git.exe' 'Git.Git'
Ensure-Command 'go.exe' 'GoLang.Go'
Ensure-Command 'node.exe' 'OpenJS.NodeJS.LTS'
Ensure-Command 'npx.cmd' 'OpenJS.NodeJS.LTS'
$env:GOWORK = 'off'
$env:CGO_ENABLED = '1'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
$goVersion = & go.exe env GOVERSION
if ($LASTEXITCODE -ne 0 -or $goVersion -notmatch '^go(\d+)\.(\d+)') { throw 'Could not determine the Go version.' }
if ([int]$Matches[1] -lt 1 -or ([int]$Matches[1] -eq 1 -and [int]$Matches[2] -lt 26)) {
    throw 'Go 1.26 or newer is required. Upgrade Go, then rerun.'
}
$nodeVersion = & node.exe --version
if ($LASTEXITCODE -ne 0 -or $nodeVersion -notmatch '^v(\d+)\.(\d+)' -or [int]$Matches[1] -lt 22 -or ([int]$Matches[1] -eq 22 -and [int]$Matches[2] -lt 12)) {
    throw 'Node.js 22.12 or newer is required.'
}

$MsysRoot = [IO.Path]::GetFullPath($MsysRoot)
$bash = Join-Path $MsysRoot 'usr\bin\bash.exe'
if (-not (Test-Path $bash)) { Install-Package 'MSYS2.MSYS2' }
if (-not (Test-Path $bash)) { throw 'MSYS2 not found. Pass its installation directory to -MsysRoot.' }
$compilerBin = Join-Path $MsysRoot 'ucrt64\bin'
$gcc = Join-Path $compilerBin 'gcc.exe'
$pkgconf = Join-Path $compilerBin 'pkgconf.exe'
if (-not (Test-Path $gcc) -or -not (Test-Path $pkgconf) -or -not (Test-Path (Join-Path $MsysRoot 'ucrt64\etc\ssl\certs\ca-bundle.crt'))) {
    Invoke-Native $bash @('-lc', 'pacman -S --needed --noconfirm mingw-w64-ucrt-x86_64-gcc mingw-w64-ucrt-x86_64-pkgconf mingw-w64-ucrt-x86_64-ca-certificates')
}
if (-not (Test-Path $gcc) -or -not (Test-Path $pkgconf)) { throw 'MSYS2 UCRT64 compiler installation failed. Update MSYS2 and rerun.' }
$env:CC = $gcc
$env:CXX = Join-Path $compilerBin 'g++.exe'
$env:PKG_CONFIG = $pkgconf
$env:Path = "$compilerBin;$(Join-Path $MsysRoot 'usr\bin');$env:Path"

$OutputDir = [IO.Path]::GetFullPath($OutputDir)
New-Item -ItemType Directory -Path $OutputDir -Force | Out-Null
$stage = Join-Path $repo ('third_party\.botworks-build-' + [Guid]::NewGuid().ToString('N'))
$bin = Join-Path $stage 'app'
New-Item -ItemType Directory -Path $bin -Force | Out-Null
try {
    # LadybugDB 0.22.3 links OpenSSL 3. MSYS2 may already ship OpenSSL 4,
    # so extract the verified OpenSSL 3 package privately. Do not downgrade
    # the operator's MSYS2 installation or mix its OpenSSL ABI with this one.
    $opensslPackage = 'mingw-w64-ucrt-x86_64-openssl-3.6.5-1-any.pkg.tar.zst'
    $opensslArchive = Join-Path $stage $opensslPackage
    Invoke-WebRequest -UseBasicParsing -Uri "https://repo.msys2.org/mingw/ucrt64/$opensslPackage" -OutFile $opensslArchive
    if ((Get-FileHash -Algorithm SHA256 -LiteralPath $opensslArchive).Hash -ne '773e021ebad83f14b5c103db467411e8ff064663e1c7e7f730e2be72f4117064') {
        throw 'OpenSSL package checksum mismatch.'
    }
    $bsdtar = Join-Path $MsysRoot 'usr\bin\bsdtar.exe'
    if (-not (Test-Path $bsdtar)) { Invoke-Native $bash @('-lc','pacman -S --needed --noconfirm libarchive') }
    if (-not (Test-Path $bsdtar)) { throw 'MSYS2 bsdtar is required to extract the pinned OpenSSL package.' }
    $opensslExtract = Join-Path $stage 'openssl'
    New-Item -ItemType Directory -Path $opensslExtract -Force | Out-Null
    Invoke-Native $bsdtar @('-xf',$opensslArchive,'-C',$opensslExtract)
    $opensslPrefix = Join-Path $opensslExtract 'ucrt64'
    $opensslBin = Join-Path $opensslPrefix 'bin'
    $opensslLib = Join-Path $opensslPrefix 'lib'
    # Relocate the package's pkg-config files to the private install prefix.
    $env:PKG_CONFIG_LIBDIR = Join-Path $opensslLib 'pkgconfig'
    $env:PKG_CONFIG_PATH = $env:PKG_CONFIG_LIBDIR
    # The archived files contain an MSYS2 prefix, including a self-referential
    # prefix assignment. Write the equivalent relocated OpenSSL package entry.
    $prefix = $opensslPrefix.Replace('\','/')
    $pcText = @"
prefix=$prefix
Name: OpenSSL
Description: Verified OpenSSL 3 runtime
Version: 3.6.5
Libs: -L"$prefix/lib" -lssl -lcrypto
Cflags: -I"$prefix/include"
"@
    [IO.File]::WriteAllText((Join-Path $env:PKG_CONFIG_LIBDIR 'openssl.pc'),$pcText,(New-Object Text.UTF8Encoding($false)))
    $env:Path = "$opensslBin;$env:Path"
    $certificateBundle = Join-Path $MsysRoot 'ucrt64\etc\ssl\certs\ca-bundle.crt'
    if (Test-Path $certificateBundle) { $env:SSL_CERT_FILE = $certificateBundle }
    Invoke-Native $pkgconf @('--exists','openssl')
    $opensslVersion = & $pkgconf --modversion openssl
    if ($LASTEXITCODE -ne 0 -or $opensslVersion -notmatch '^3\.') { throw 'The compiler must use the private OpenSSL 3 package.' }
    $driver = Join-Path $repo 'third_party\go-ladybug'
    $driverCommit = '42bbf464c74c59088f59691dbd9f204015be3463'
    New-Item -ItemType Directory -Path (Split-Path -Parent $driver) -Force | Out-Null
    if (-not (Test-Path $driver)) {
        $checkout = Join-Path $stage 'driver'
        Invoke-Native git.exe @('init', '-q', $checkout)
        Invoke-Native git.exe @('-C', $checkout, 'remote', 'add', 'origin', 'https://github.com/LadybugDB/go-ladybug')
        Invoke-Native git.exe @('-C', $checkout, 'fetch', '-q', '--depth', '1', 'origin', $driverCommit)
        Invoke-Native git.exe @('-C', $checkout, 'checkout', '-q', '--detach', 'FETCH_HEAD')
        Move-Item -LiteralPath $checkout -Destination $driver
    }
    $actualCommit = & git.exe -C $driver rev-parse HEAD
    if ($LASTEXITCODE -ne 0 -or $actualCommit -ne $driverCommit) {
        throw 'The existing LadybugDB driver is not the pinned checkout. Move it aside and rerun.'
    }
    $lib = Join-Path $driver 'lib'
    $stamp = Join-Path $lib '.botworks-0.22.3-windows-x64'
    if (-not (Test-Path $stamp) -or -not (Test-Path (Join-Path $lib 'lbug_shared.dll')) -or -not (Test-Path (Join-Path $lib 'lbug_shared.lib')) -or -not (Test-Path (Join-Path $lib 'lbug.h'))) {
        $archive = Join-Path $stage 'liblbug-windows-x86_64.zip'
        Invoke-WebRequest -UseBasicParsing -Uri 'https://github.com/LadybugDB/ladybug/releases/download/v0.22.3/liblbug-windows-x86_64.zip' -OutFile $archive
        $digest = (Get-FileHash -Algorithm SHA256 -LiteralPath $archive).Hash
        if ($digest -ne 'bbf1c20aa2ae49559c6a70ca797c01bb9b90f182f3ae31a5e485562c2ccc6beb') {
            throw 'LadybugDB release checksum mismatch.'
        }
        New-Item -ItemType Directory -Path $lib -Force | Out-Null
        Expand-Archive -LiteralPath $archive -DestinationPath $lib -Force
        New-Item -ItemType File -Path $stamp -Force | Out-Null
    }
    $env:Path = "$lib;$env:Path"

    Push-Location (Join-Path $repo 'agent-jk\ui')
    try {
        Invoke-Native npx.cmd @('--yes','pnpm@9.15.9','install','--frozen-lockfile')
        Invoke-Native npx.cmd @('--yes','pnpm@9.15.9','build')
    } finally { Pop-Location }
    $extensions = Join-Path $bin 'third_party\ladybug-ext'
    New-Item -ItemType Directory -Path $extensions -Force | Out-Null
    # Use a private OS profile for the setup tool, so the exact engine cache
    # (including shared extension dependencies) travels with the package.
    $extensionHome = Join-Path $stage 'extension-home'
    New-Item -ItemType Directory -Path $extensionHome -Force | Out-Null
    $extensionSetup = Join-Path $stage 'lbug-setup.exe'
    Push-Location (Join-Path $repo 'shards\memory')
    try { Invoke-Native go.exe @('build','-o',$extensionSetup,'./tools/lbug-setup') } finally { Pop-Location }
    $previousProfile = $env:USERPROFILE
    try {
        $env:USERPROFILE = $extensionHome
        Invoke-Native $extensionSetup @($extensions)
    } finally { $env:USERPROFILE = $previousProfile }
    $nativeCache = Join-Path $extensionHome '.lbdb\extension'
    if (-not (Test-Path -LiteralPath $nativeCache -PathType Container)) { throw 'LadybugDB did not provision its extension cache.' }
    Copy-Item -LiteralPath $nativeCache -Destination (Join-Path $bin 'third_party\ladybug-cache') -Recurse
    Push-Location (Join-Path $repo 'agent-jk')
    try {
        Invoke-Native go.exe @('build','-tags','embedui','-o',(Join-Path $bin 'agent-jk.exe'),'.')
        Invoke-Native go.exe @('build','-o',(Join-Path $bin 'karta-bridge.exe'),'./cmd/karta')
    } finally { Pop-Location }
    Push-Location (Join-Path $repo 'desktop')
    try { Invoke-Native go.exe @('build','-ldflags','-H windowsgui','-o',(Join-Path $bin 'karta.exe'),'.') } finally { Pop-Location }
    Copy-Item -LiteralPath (Join-Path $lib 'lbug_shared.dll') -Destination $bin
    foreach ($dllName in 'libssl-3-x64.dll','libcrypto-3-x64.dll') { Copy-Item -LiteralPath (Join-Path $opensslBin $dllName) -Destination $bin }

    # Include native runtime dependencies from the maintained MSYS2 packages.
    # Walk imports so transitive DLLs are shipped beside the executables too.
    $objdump = Join-Path $compilerBin 'objdump.exe'
    $queue = New-Object 'System.Collections.Generic.Queue[string]'
    $seen = @{}
    Get-ChildItem -LiteralPath $bin -Recurse -File | Where-Object {
        $_.Extension -in '.exe','.dll','.lbug_extension'
    } | ForEach-Object { $queue.Enqueue($_.FullName) }
    while ($queue.Count -gt 0) {
        $binary = $queue.Dequeue()
        if ($seen.ContainsKey($binary)) { continue }
        $seen[$binary] = $true
        $imports = & $objdump -p $binary
        if ($LASTEXITCODE -ne 0) { throw "Could not inspect native imports: $binary" }
        foreach ($line in $imports) {
            if ($line -match 'DLL Name:\s+([^\s]+)') {
                $name = $Matches[1]
                $dll = Join-Path $compilerBin $name
                $destination = Join-Path $bin $name
                if ((Test-Path $dll) -and -not (Test-Path $destination)) {
                    Copy-Item -LiteralPath $dll -Destination $destination
                    $queue.Enqueue($destination)
                }
            }
        }
    }
    # Create a Windows icon from the committed 192px PNG (ICO supports PNG data).
    $png = [IO.File]::ReadAllBytes((Join-Path $repo 'branding\assets\icon-192.png'))
    $iconPath = Join-Path $bin 'Botworks.ico'
    $writer = New-Object IO.BinaryWriter([IO.File]::Create($iconPath))
    try {
        $writer.Write([uint16]0); $writer.Write([uint16]1); $writer.Write([uint16]1)
        $writer.Write([byte]192); $writer.Write([byte]192); $writer.Write([byte]0); $writer.Write([byte]0)
        $writer.Write([uint16]1); $writer.Write([uint16]32); $writer.Write([uint32]$png.Length); $writer.Write([uint32]22)
        $writer.Write($png)
    } finally { $writer.Dispose() }
    $licenses = Join-Path $bin 'licenses'
    New-Item -ItemType Directory -Path $licenses -Force | Out-Null
    Copy-Item -LiteralPath (Join-Path $repo 'LICENSE') -Destination (Join-Path $licenses 'Botworks.txt')
    Invoke-Native node.exe @((Join-Path $repo 'scripts\collect-license-notices.mjs'),(Join-Path $licenses 'dependency-notices.txt'))
    Invoke-WebRequest -UseBasicParsing -Uri 'https://raw.githubusercontent.com/LadybugDB/ladybug/v0.22.3/LICENSE' -OutFile (Join-Path $licenses 'ladybug.txt')
    Copy-Item -LiteralPath (Join-Path $driver 'LICENSE') -Destination (Join-Path $licenses 'go-ladybug.txt')
    $opensslLicense = Join-Path $opensslPrefix 'share\licenses\openssl'
    if (Test-Path $opensslLicense) { Copy-Item -LiteralPath $opensslLicense -Destination (Join-Path $licenses 'openssl') -Recurse }
    $compilerLicenses = Join-Path $MsysRoot 'ucrt64\share\licenses'
    foreach ($folder in 'gcc','gcc-libs','winpthreads') {
        $notice = Join-Path $compilerLicenses $folder
        if (Test-Path $notice) { Copy-Item -LiteralPath $notice -Destination (Join-Path $licenses $folder) -Recurse }
    }
    $archivePath = Join-Path $OutputDir 'Botworks-windows-x64.zip'
    $checksumPath = "$archivePath.sha256"
    Compress-Archive -Path (Join-Path $bin '*') -DestinationPath $archivePath -CompressionLevel Optimal -Force
    $digest = (Get-FileHash -Algorithm SHA256 -LiteralPath $archivePath).Hash.ToLowerInvariant()
    Set-Content -LiteralPath $checksumPath -Value $digest -Encoding ASCII
    Write-Host "Created $archivePath and $checksumPath"
} finally {
    if (Test-Path $stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
}
