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

$Asset = "packjail-windows-$Arch.exe"
$Base = "https://github.com/$Repo/releases"
if ($Version -eq "latest") {
  $Url = "$Base/latest/download/$Asset"
} else {
  $Url = "$Base/download/$Version/$Asset"
}

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
$Target = Join-Path $InstallDir "packjail.exe"
$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ([System.IO.Path]::GetRandomFileName())

try {
  Write-Host "packjail: downloading $Url"
  Invoke-WebRequest -Uri $Url -OutFile $Tmp -UseBasicParsing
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
Write-Host "packjail: run 'packjail.exe setup' to enable default install wrapping"
