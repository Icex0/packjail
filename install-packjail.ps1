param(
  [string] $Version = $env:PACKJAIL_VERSION,
  [string] $InstallDir = $env:PACKJAIL_INSTALL_DIR,
  [string] $Repo = $env:PACKJAIL_REPO
)

$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($Version)) {
  $Version = "latest"
}
if ([string]::IsNullOrWhiteSpace($InstallDir)) {
  $InstallDir = Join-Path $env:LOCALAPPDATA "Programs\packjail"
}
if ([string]::IsNullOrWhiteSpace($Repo)) {
  $Repo = "Icex0/packjail"
}

switch ($env:PROCESSOR_ARCHITECTURE) {
  "AMD64" { $Arch = "amd64" }
  "ARM64" { $Arch = "arm64" }
  default {
    throw "unsupported architecture: $env:PROCESSOR_ARCHITECTURE"
  }
}

$Base = "https://github.com/$Repo/releases"

function Get-PackJailAssetUrl([string] $AssetName) {
  if ($Version -eq "latest") {
    return "$Base/latest/download/$AssetName"
  }
  return "$Base/download/$Version/$AssetName"
}

$Asset = "packjail-windows-$Arch.exe"
$Url = Get-PackJailAssetUrl $Asset

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
$Target = Join-Path $InstallDir "packjail.exe"
$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ([System.IO.Path]::GetRandomFileName())

function Invoke-PackJailDownload([string] $Uri, [string] $OutFile) {
  if (Get-Command curl.exe -ErrorAction SilentlyContinue) {
    & curl.exe --fail --location --silent --show-error --connect-timeout 15 --max-time 60 --output $OutFile $Uri
    if ($LASTEXITCODE -ne 0) {
      throw "download failed with curl exit code $LASTEXITCODE"
    }
    return
  }

  Invoke-WebRequest -Uri $Uri -OutFile $OutFile -UseBasicParsing -TimeoutSec 60
}

function ConvertTo-PackJailWslPath([string] $Path) {
  $FullPath = [System.IO.Path]::GetFullPath($Path)
  if ($FullPath.Length -lt 3 -or $FullPath[1] -ne ":") {
    throw "cannot convert path to WSL path: $Path"
  }

  $Drive = $FullPath.Substring(0, 1).ToLowerInvariant()
  $Rest = $FullPath.Substring(2).Replace("\", "/")
  return "/mnt/$Drive$Rest"
}

function ConvertTo-PackJailShellLiteral([string] $Text) {
  return "'" + ($Text -replace "'", "'\''") + "'"
}

function Test-PackJailWslReady {
  & wsl.exe -e sh -lc "true" *> $null
  return $LASTEXITCODE -eq 0
}

function Install-PackJailIntoWsl {
  if (-not (Get-Command wsl.exe -ErrorAction SilentlyContinue)) {
    Write-Host "packjail: warning: WSL2 is required on Windows; install it with 'wsl --install'"
    return
  }

  Write-Host "packjail: checking WSL2 default distro"
  if (-not (Test-PackJailWslReady)) {
    Write-Host "packjail: warning: WSL2 is installed, but no usable Linux distro is ready"
    Write-Host "packjail: run 'wsl --install Ubuntu', finish its first-run setup, then rerun this installer"
    return
  }

  $LinuxAsset = "packjail-linux-$Arch"
  $LinuxUrl = Get-PackJailAssetUrl $LinuxAsset
  $LinuxTmp = Join-Path ([System.IO.Path]::GetTempPath()) ([System.IO.Path]::GetRandomFileName())

  try {
    Write-Host "packjail: downloading $LinuxUrl"
    Invoke-PackJailDownload $LinuxUrl $LinuxTmp

    $WslBin = ConvertTo-PackJailShellLiteral (ConvertTo-PackJailWslPath $LinuxTmp)
    $InstallScript = "set -eu; install -m 0755 $WslBin /usr/local/bin/packjail 2>/dev/null || sudo install -m 0755 $WslBin /usr/local/bin/packjail"
    & wsl.exe -e sh -lc $InstallScript
    if ($LASTEXITCODE -ne 0) {
      Write-Host "packjail: warning: could not install packjail inside WSL"
      Write-Host "packjail: install it inside WSL with the Linux installer, then rerun this installer"
      return
    }
  } finally {
    if (Test-Path $LinuxTmp) {
      Remove-Item -Force $LinuxTmp
    }
  }

  Write-Host "packjail: installed inside WSL default distro"

  & wsl.exe -e sh -lc "command -v bwrap >/dev/null 2>&1" *> $null
  if ($LASTEXITCODE -ne 0) {
    Write-Host "packjail: warning: bubblewrap is missing inside WSL"
    Write-Host "packjail: inside Ubuntu/Debian WSL, run 'sudo apt install bubblewrap'"
  }
}

try {
  Write-Host "packjail: downloading $Url"
  Invoke-PackJailDownload $Url $Tmp
  Move-Item -Force $Tmp $Target
} finally {
  if (Test-Path $Tmp) {
    Remove-Item -Force $Tmp
  }
}

$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
$PathParts = @()
if (-not [string]::IsNullOrWhiteSpace($UserPath)) {
  $PathParts = $UserPath -split ";"
}
if ($PathParts -notcontains $InstallDir) {
  $NewPath = if ([string]::IsNullOrWhiteSpace($UserPath)) { $InstallDir } else { "$UserPath;$InstallDir" }
  [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
  $env:Path = "$env:Path;$InstallDir"
  Write-Host "packjail: added $InstallDir to the user PATH"
}

Write-Host "packjail: installed to $Target"
Install-PackJailIntoWsl
Write-Host "packjail: run 'packjail.exe setup' to enable default install wrapping"
