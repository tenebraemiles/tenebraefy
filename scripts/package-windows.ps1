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
    $Version = "0.2.11"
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

# Parses normal (non-delay) PE import DLL names from a Windows .exe or .dll.
function Get-PEImportDlls {
    param([Parameter(Mandatory = $true)][string]$Path)

    $bytes = [System.IO.File]::ReadAllBytes($Path)
    if ($bytes.Length -lt 64 -or $bytes[0] -ne 0x4D -or $bytes[1] -ne 0x5A) {
        return @()
    }

    $peOffset = [BitConverter]::ToInt32($bytes, 0x3C)
    if ($peOffset -le 0 -or ($peOffset + 24) -gt $bytes.Length) {
        return @()
    }
    if ($bytes[$peOffset] -ne 0x50 -or $bytes[$peOffset + 1] -ne 0x45 -or
        $bytes[$peOffset + 2] -ne 0x00 -or $bytes[$peOffset + 3] -ne 0x00) {
        return @()
    }

    $numSections   = [BitConverter]::ToUInt16($bytes, $peOffset + 6)
    $optHeaderSize = [BitConverter]::ToUInt16($bytes, $peOffset + 20)
    $optOffset     = $peOffset + 24
    if (($optOffset + $optHeaderSize) -gt $bytes.Length -or $optHeaderSize -lt 2) {
        return @()
    }

    $magic = [BitConverter]::ToUInt16($bytes, $optOffset)
    if ($magic -eq 0x20B) {
        # PE32+ (64-bit)
        $numRvaOffset = $optOffset + 108
        $ddBase       = $optOffset + 112
    } elseif ($magic -eq 0x10B) {
        # PE32 (32-bit)
        $numRvaOffset = $optOffset + 92
        $ddBase       = $optOffset + 96
    } else {
        return @()
    }

    if (($ddBase + 16) -gt $bytes.Length) {
        return @()
    }
    $numDataDirs = [BitConverter]::ToUInt32($bytes, $numRvaOffset)
    if ($numDataDirs -lt 2) {
        return @()
    }

    # Data Directory[1] = Import Table
    $importRva = [BitConverter]::ToUInt32($bytes, $ddBase + 8)
    if ($importRva -eq 0) {
        return @()
    }

    $secOffset = $optOffset + $optHeaderSize
    $sections  = New-Object System.Collections.Generic.List[object]
    for ($i = 0; $i -lt $numSections; $i++) {
        $s = $secOffset + ($i * 40)
        if (($s + 40) -gt $bytes.Length) { break }
        $vSize   = [BitConverter]::ToUInt32($bytes, $s + 8)
        $va      = [BitConverter]::ToUInt32($bytes, $s + 12)
        $rawSize = [BitConverter]::ToUInt32($bytes, $s + 16)
        $rawPtr  = [BitConverter]::ToUInt32($bytes, $s + 20)
        $span    = if ($vSize -gt 0) { [Math]::Min($vSize, $rawSize) } else { $rawSize }
        $sections.Add([PSCustomObject]@{
            VA     = $va
            Span   = $span
            RawPtr = $rawPtr
        })
    }

    $rvaToOffset = {
        param([uint32]$rva)
        foreach ($sec in $sections) {
            if ($sec.Span -gt 0 -and $rva -ge $sec.VA -and $rva -lt ($sec.VA + $sec.Span)) {
                return [int]($sec.RawPtr + ($rva - $sec.VA))
            }
        }
        return -1
    }

    $impOff = & $rvaToOffset $importRva
    if ($impOff -lt 0) {
        return @()
    }

    $dlls = New-Object System.Collections.Generic.List[string]
    while (($impOff + 20) -le $bytes.Length) {
        $nameRva = [BitConverter]::ToUInt32($bytes, $impOff + 12)
        if ($nameRva -eq 0) { break }
        $nameOff = & $rvaToOffset $nameRva
        if ($nameOff -ge 0 -and $nameOff -lt $bytes.Length) {
            $end = $nameOff
            while ($end -lt $bytes.Length -and $bytes[$end] -ne 0) { $end++ }
            if ($end -gt $nameOff) {
                $dlls.Add([System.Text.Encoding]::ASCII.GetString($bytes, $nameOff, $end - $nameOff))
            }
        }
        $impOff += 20
    }
    return $dlls.ToArray()
}

# Resolve the active MSYS2/MinGW toolchain bin directory so DLLs are always
# copied directly from the matching toolchain (avoiding ldd POSIX path issues
# and PATH shadowing from unrelated toolchains such as Strawberry Perl or Git).
$ToolchainDirs = New-Object System.Collections.Generic.List[string]
$SeenDirs = @{}
$AddToolchainDir = {
    param([string]$Dir)
    if ([string]::IsNullOrWhiteSpace($Dir)) { return }
    if (-not (Test-Path $Dir -PathType Container)) { return }
    $resolved = (Resolve-Path $Dir).Path
    $key = $resolved.ToLowerInvariant()
    if (-not $SeenDirs.ContainsKey($key)) {
        $SeenDirs[$key] = $true
        $ToolchainDirs.Add($resolved)
    }
}

if ($env:CC -and (Test-Path $env:CC -PathType Leaf)) {
    & $AddToolchainDir (Split-Path $env:CC -Parent)
}
if ($WinDeployQt) {
    & $AddToolchainDir (Split-Path $WinDeployQt.Source -Parent)
}
$GccCmd = Get-Command gcc -ErrorAction SilentlyContinue
if ($GccCmd) {
    & $AddToolchainDir (Split-Path $GccCmd.Source -Parent)
}
if ($ToolchainDirs.Count -eq 0) {
    foreach ($p in ($env:PATH -split ';')) {
        if ($p -match 'ucrt64|mingw64|clang64') {
            & $AddToolchainDir $p
        }
    }
}
if ($ToolchainDirs.Count -eq 0) {
    throw "Could not locate MSYS2/MinGW toolchain bin directory for bundling runtime DLLs."
}

Write-Host "Collecting transitive runtime DLLs from: $($ToolchainDirs -join '; ')"

# Copy all transitive MSYS2/MinGW/GCC/audio runtime DLLs next to tenebraefy.exe.
$Sys32Dir = Join-Path $env:SystemRoot "System32"
$Scanned = @{}
$CopiedCount = 0
do {
    $CopiedAny = $false
    $Binaries = Get-ChildItem -Path $StageDir -Recurse -File | Where-Object { $_.Extension -in @('.exe', '.dll') }
    foreach ($bin in $Binaries) {
        $binKey = $bin.FullName.ToLowerInvariant()
        if ($Scanned.ContainsKey($binKey)) { continue }
        $Scanned[$binKey] = $true

        foreach ($dllName in (Get-PEImportDlls -Path $bin.FullName)) {
            $lower = $dllName.ToLowerInvariant()
            if ($lower -like 'api-ms-win-*' -or $lower -like 'ext-ms-win-*') { continue }
            if (Test-Path (Join-Path $Sys32Dir $dllName) -PathType Leaf) { continue }
            $dest = Join-Path $StageDir $dllName
            if (Test-Path $dest) { continue }
            foreach ($dir in $ToolchainDirs) {
                $candidate = Join-Path $dir $dllName
                if (Test-Path $candidate -PathType Leaf) {
                    $canonicalName = (Get-Item $candidate).Name
                    $canonicalDest = Join-Path $StageDir $canonicalName
                    if (-not (Test-Path $canonicalDest)) {
                        Copy-Item $candidate $canonicalDest
                        $CopiedCount++
                        $CopiedAny = $true
                    }
                    break
                }
            }
        }
    }
} while ($CopiedAny)

Write-Host "Bundled $CopiedCount transitive runtime DLL(s)."

# Verify that every non-Windows-system DLL imported by any staged binary is present.
$StagedDlls = @{}
Get-ChildItem -Path $StageDir -File | Where-Object { $_.Extension -ieq '.dll' } | ForEach-Object {
    $StagedDlls[$_.Name.ToLowerInvariant()] = $true
}
$MissingDlls = @{}

Get-ChildItem -Path $StageDir -Recurse -File | Where-Object { $_.Extension -in @('.exe', '.dll') } | ForEach-Object {
    $relBin = $_.FullName.Substring($StageDir.Length).TrimStart('\')
    foreach ($dllName in (Get-PEImportDlls -Path $_.FullName)) {
        $key = $dllName.ToLowerInvariant()
        if ($StagedDlls.ContainsKey($key)) { continue }
        if ($key -like 'api-ms-win-*' -or $key -like 'ext-ms-win-*') { continue }
        if (Test-Path (Join-Path $Sys32Dir $dllName) -PathType Leaf) { continue }
        if (-not $MissingDlls.ContainsKey($key)) {
            $MissingDlls[$key] = New-Object System.Collections.Generic.List[string]
        }
        if (-not $MissingDlls[$key].Contains($relBin)) {
            $MissingDlls[$key].Add($relBin)
        }
    }
}

if ($MissingDlls.Count -gt 0) {
    $details = foreach ($k in ($MissingDlls.Keys | Sort-Object)) {
        "  - $k (required by: $(($MissingDlls[$k] | Select-Object -First 5) -join ', '))"
    }
    throw ("Missing non-system runtime DLLs in staged Windows bundle:`n" + ($details -join "`n"))
}

Write-Host "Verified all PE DLL imports in staged bundle ($($StagedDlls.Count) DLLs staged)."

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
