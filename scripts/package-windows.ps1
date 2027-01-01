#Requires -Version 5.1
<#
.SYNOPSIS
    Builds and bundles Tenebraefy for Windows 11 (x86_64) as both a self-contained
    portable ZIP and an Inno Setup installer (.exe).
.DESCRIPTION
    Run from an MSYS2 UCRT64 environment where Qt 6, Go, pkg-config, libvorbis,
    libogg, flac, and mpg123 are installed:
      pacman -S --needed mingw-w64-ucrt-x86_64-toolchain \
        mingw-w64-ucrt-x86_64-pkgconf mingw-w64-ucrt-x86_64-qt6-base \
        mingw-w64-ucrt-x86_64-libogg mingw-w64-ucrt-x86_64-libvorbis \
        mingw-w64-ucrt-x86_64-flac mingw-w64-ucrt-x86_64-mpg123
#>
param(
    [string]$Version = $env:VERSION,
    [ValidateSet("all", "portable", "installer")]
    [string]$Target = "all"
)

$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($Version)) {
    $Version = "0.2.0"
}

$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
$DistDir  = Join-Path $RepoRoot "dist"
$StageDir = Join-Path $DistDir "Tenebraefy-$Version-windows-x86_64"
$ZipPath  = Join-Path $DistDir "Tenebraefy-$Version-windows-x86_64-portable.zip"
$SysoPath = Join-Path $RepoRoot "cmd/tenebraefy/rsrc_windows_amd64.syso"

if (Test-Path $StageDir) { Remove-Item -Recurse -Force $StageDir }
if (Test-Path $ZipPath)  { Remove-Item -Force $ZipPath }
New-Item -ItemType Directory -Force -Path $StageDir | Out-Null

# Parse numeric version components for VERSIONINFO.
$VerParts = ($Version -replace '[^0-9.]', '').Split('.')
$VerMaj = if ($VerParts.Length -ge 1 -and $VerParts[0] -ne '') { [int]$VerParts[0] } else { 0 }
$VerMin = if ($VerParts.Length -ge 2 -and $VerParts[1] -ne '') { [int]$VerParts[1] } else { 0 }
$VerPat = if ($VerParts.Length -ge 3 -and $VerParts[2] -ne '') { [int]$VerParts[2] } else { 0 }

# Embed Windows 11 Per-Monitor DPI v2 manifest, icon, and VERSIONINFO.
$Windres = Get-Command windres -ErrorAction SilentlyContinue
if ($Windres) {
    $WinPkgDir = Join-Path $RepoRoot "packaging/windows"
    $TmpRc = Join-Path $WinPkgDir ".tenebraefy-build.rc"
    Push-Location $WinPkgDir
    try {
        $RcText = @"
#define APP_VER_MAJOR $VerMaj
#define APP_VER_MINOR $VerMin
#define APP_VER_PATCH $VerPat
#define APP_VER_STR "$Version"
#include "tenebraefy.rc"
"@
        Set-Content -Path $TmpRc -Value $RcText -Encoding ASCII
        & windres -O coff -i $TmpRc -o $SysoPath
        if ($LASTEXITCODE -ne 0) { throw "windres failed with exit code $LASTEXITCODE" }
    } finally {
        if (Test-Path $TmpRc) { Remove-Item -Force $TmpRc }
        Pop-Location
    }
}

Push-Location $RepoRoot
try {
    $env:CGO_ENABLED = "1"
    $OutExe = Join-Path $StageDir "tenebraefy.exe"
    $LdFlags = "-H=windowsgui -s -w -X main.version=$Version"
    Write-Host "Building $OutExe (version $Version)..."
    & go build -trimpath -ldflags $LdFlags -o $OutExe ./cmd/tenebraefy
    if ($LASTEXITCODE -ne 0) { throw "go build failed with exit code $LASTEXITCODE" }
} finally {
    Pop-Location
    if (Test-Path $SysoPath) { Remove-Item -Force $SysoPath }
}

# Deploy Qt 6 runtime DLLs and Windows platform/style/imageformats plugins.
$WinDeployQt = Get-Command windeployqt6 -ErrorAction SilentlyContinue
if (-not $WinDeployQt) {
    $WinDeployQt = Get-Command windeployqt-qt6 -ErrorAction SilentlyContinue
}
if (-not $WinDeployQt) {
    $WinDeployQt = Get-Command windeployqt -ErrorAction SilentlyContinue
}
if ($WinDeployQt) {
    Write-Host "Deploying Qt 6 runtime with $($WinDeployQt.Name)..."
    & $WinDeployQt.Source --release --no-translations --no-opengl-sw (Join-Path $StageDir "tenebraefy.exe")
    if ($LASTEXITCODE -ne 0) { throw "windeployqt failed with exit code $LASTEXITCODE" }
} else {
    Write-Warning "windeployqt6 not found on PATH; Qt DLLs were not bundled automatically."
}

# Copy all transitive MSYS2/MinGW/audio runtime DLLs next to tenebraefy.exe.
$Ldd = Get-Command ldd -ErrorAction SilentlyContinue
if ($Ldd) {
    $MsysRoot = (Split-Path (Split-Path $Ldd.Source -Parent) -Parent).ToLowerInvariant()
    $Scanned = @{}
    $PrevEAP = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        do {
            $CopiedAny = $false
            $Binaries = Get-ChildItem -Path $StageDir -Recurse -File | Where-Object { $_.Extension -in @('.exe', '.dll') }
            foreach ($bin in $Binaries) {
                if ($Scanned.ContainsKey($bin.FullName)) { continue }
                $Scanned[$bin.FullName] = $true
                $Deps = & $Ldd.Source $bin.FullName 2>$null
                foreach ($line in $Deps) {
                    if ($line -match '=>\s+([^\s]+)\s+\(') {
                        $dllPath = $Matches[1]
                        if ($dllPath -match '^/([a-zA-Z])/(.*)$') {
                            $dllPath = "$($Matches[1].ToUpper()):\$($Matches[2] -replace '/', '\')"
                        }
                        if ((Test-Path $dllPath) -and ($dllPath.ToLowerInvariant().StartsWith($MsysRoot) -or $dllPath -match 'ucrt64|mingw64')) {
                            $dest = Join-Path $StageDir (Split-Path $dllPath -Leaf)
                            if (-not (Test-Path $dest)) {
                                Copy-Item $dllPath $dest
                                $CopiedAny = $true
                            }
                        }
                    }
                }
            }
        } while ($CopiedAny)
    } finally {
        $ErrorActionPreference = $PrevEAP
    }
}

Copy-Item (Join-Path $RepoRoot "LICENSE") (Join-Path $StageDir "LICENSE.txt")
Copy-Item (Join-Path $RepoRoot "THIRD-PARTY-NOTICES.md") (Join-Path $StageDir "THIRD-PARTY-NOTICES.md")
Copy-Item (Join-Path $RepoRoot "README.md") (Join-Path $StageDir "README.md")

if ($Target -in @("all", "portable")) {
    Write-Host "Creating portable ZIP: $ZipPath..."
    Compress-Archive -Path (Join-Path $StageDir "*") -DestinationPath $ZipPath -Force
    Write-Host "Portable ZIP ready: $ZipPath"
}

# Build Windows 11 Installer (.exe) with Inno Setup.
if ($Target -in @("all", "installer")) {
    $Iscc = Get-Command iscc -ErrorAction SilentlyContinue
    if (-not $Iscc) {
        foreach ($candidate in @(
            "C:\Program Files (x86)\Inno Setup 6\ISCC.exe",
            "C:\Program Files\Inno Setup 6\ISCC.exe"
        )) {
            if (Test-Path $candidate) {
                $Iscc = Get-Item $candidate
                break
            }
        }
    }
    if ($Iscc) {
        $IsccPath = if ($Iscc.PSObject.Properties['Source']) { $Iscc.Source } else { $Iscc.FullName }
        $IssFile = Join-Path $RepoRoot "packaging/windows/tenebraefy.iss"
        Write-Host "Building Windows installer with $IsccPath..."
        & $IsccPath "/DAppVersion=$Version" "/DSourceDir=$StageDir" "/DOutputDir=$DistDir" $IssFile
        if ($LASTEXITCODE -ne 0) { throw "ISCC failed with exit code $LASTEXITCODE" }
        Write-Host "Installer ready: $(Join-Path $DistDir "Tenebraefy-$Version-windows-x86_64-setup.exe")"
    } elseif ($Target -eq "installer") {
        throw "Inno Setup (ISCC.exe) is required for -Target installer but was not found."
    } else {
        Write-Warning "Inno Setup (ISCC.exe) not found; skipping Windows installer build."
    }
}
