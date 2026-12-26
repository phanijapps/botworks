#requires -Version 5.1
<#
.SYNOPSIS
Wrap a verified Windows release ZIP in a double-clickable NSIS installer.
.PARAMETER PackageDir
Directory containing the ZIP and its SHA256 checksum from build-windows.ps1.
.PARAMETER Version
Release version, with or without the v prefix.
.PARAMETER Makensis
Path to the NSIS compiler. Defaults to its normal Windows installation path.
#>
param(
    [string]$PackageDir = (Join-Path (Get-Location) 'dist'),
    [string]$Version = '0.0.0',
    [string]$Makensis = (Join-Path ${env:ProgramFiles(x86)} 'NSIS\makensis.exe')
)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$Version = $Version.TrimStart('v')
if ($Version -notmatch '^\d+\.\d+\.\d+$') { throw 'Version must use MAJOR.MINOR.PATCH.' }
$PackageDir = (Resolve-Path -LiteralPath $PackageDir).Path
$archive = Join-Path $PackageDir 'Botworks-windows-x64.zip'
$expected = (Get-Content -LiteralPath "$archive.sha256" -Raw).Trim()
if ($expected -notmatch '^[a-fA-F0-9]{64}$' -or (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $expected) {
    throw 'The Windows package checksum is invalid.'
}
if (-not (Get-Command $Makensis -ErrorAction SilentlyContinue)) {
    throw 'Install NSIS or provide its compiler path using -Makensis.'
}

$stage = Join-Path $env:TEMP ('botworks-setup-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $stage | Out-Null
try {
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $icon = Join-Path $stage 'Botworks.ico'
    $zip = [IO.Compression.ZipFile]::OpenRead($archive)
    try {
        $entry = $zip.GetEntry('Botworks.ico')
        if ($null -eq $entry) { throw 'The package is missing Botworks.ico.' }
        [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $icon)
    } finally { $zip.Dispose() }
    $output = Join-Path $PackageDir 'Botworks-windows-x64-setup.exe'
    $script = Join-Path $PSScriptRoot 'install-windows.ps1'
    $definition = Join-Path $PSScriptRoot 'windows\setup.nsi'
    & $Makensis "/DAPP_VERSION=$Version" "/DPACKAGE_ZIP=$archive" "/DPACKAGE_HASH=$archive.sha256" "/DAPP_ICON=$icon" "/DINSTALL_SCRIPT=$script" "/DOUTPUT_EXE=$output" $definition
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $output -PathType Leaf)) { throw 'NSIS setup compilation failed.' }
    $digest = (Get-FileHash -LiteralPath $output -Algorithm SHA256).Hash.ToLowerInvariant()
    Set-Content -LiteralPath "$output.sha256" -Value $digest -Encoding ASCII
    Write-Host "Created $output and $output.sha256"
} finally { Remove-Item -LiteralPath $stage -Recurse -Force }
