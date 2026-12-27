Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
Set-Location $repoRoot

$version = $env:INSTALLER_VERSION
if ([string]::IsNullOrWhiteSpace($version)) {
    throw 'INSTALLER_VERSION is required'
}
if ($version -notmatch '^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$') {
    throw "unsupported release version: $version"
}
$major = [int]$Matches[1]
$minor = [int]$Matches[2]
$patch = [int]$Matches[3]
if ($major -gt 255 -or $minor -gt 255 -or $patch -gt 255) {
    throw "release version cannot be represented as MSI ProductVersion: $version"
}
$msiVersion = "${major}.${minor}.${patch}"

$app = Join-Path $repoRoot 'build/bin/flanker.exe'
$artifact = Join-Path $repoRoot "dist/flanker-${version}-windows-amd64.msi"
$icon = Join-Path $repoRoot 'build/windows/icon.ico'
$wixSource = Join-Path $repoRoot 'build/windows/flanker.wxs'
$updaterDir = Join-Path $repoRoot 'build/bin/updater'
$helper = Join-Path $updaterDir 'installer.exe'
$manifest = Join-Path $repoRoot 'release/product.yaml'

& go run github.com/wailsapp/wails/v2/cmd/wails@v2.17.4 build -clean -trimpath -ldflags "-s -w -buildid= -X github.com/HouByte/flanker/internal/desktop.appVersion=$version" -platform windows/amd64 -webview2 embed -o flanker.exe
if ($LASTEXITCODE -ne 0) {
    throw "wails build failed with exit code $LASTEXITCODE"
}
if (-not (Test-Path -LiteralPath $app -PathType Leaf)) {
    throw "Windows executable was not produced: $app"
}

New-Item -ItemType Directory -Force -Path $updaterDir | Out-Null
& bash ./scripts/build-updater-helper.sh windows amd64 $helper
if ($LASTEXITCODE -ne 0) {
    throw "updater helper build failed with exit code $LASTEXITCODE"
}
if (-not (Test-Path -LiteralPath $helper -PathType Leaf)) {
    throw "Windows updater helper was not produced: $helper"
}

if (-not [string]::IsNullOrWhiteSpace($env:WINDOWS_CERTIFICATE_PATH) -and -not [string]::IsNullOrWhiteSpace($env:WINDOWS_CERTIFICATE_PASSWORD)) {
    & (Join-Path $repoRoot 'scripts/sign-windows.ps1') -Path $app
    & (Join-Path $repoRoot 'scripts/sign-windows.ps1') -Path $helper
}

if (-not [string]::IsNullOrWhiteSpace($env:INSTALLER_WORK_DIR)) {
    $signingDir = Join-Path $env:INSTALLER_WORK_DIR 'signing'
    New-Item -ItemType Directory -Force -Path $signingDir | Out-Null
    Copy-Item -LiteralPath (Join-Path $repoRoot 'scripts/sign-windows.ps1') -Destination (Join-Path $signingDir 'sign-windows.ps1') -Force
}

function Resolve-WixTool {
    param([Parameter(Mandatory = $true)][string]$Name)

    $command = Get-Command $Name -ErrorAction SilentlyContinue
    if ($null -ne $command) {
        return $command.Source
    }

    $roots = @()
    if (${env:ProgramFiles(x86)}) {
        $roots += Join-Path ${env:ProgramFiles(x86)} 'WiX Toolset v3.14/bin'
    }
    if ($env:ProgramFiles) {
        $roots += Join-Path $env:ProgramFiles 'WiX Toolset v3.14/bin'
    }
    foreach ($root in $roots) {
        $candidate = Join-Path $root $Name
        if (Test-Path -LiteralPath $candidate -PathType Leaf) {
            return $candidate
        }
    }
    throw "$Name was not found; WiX Toolset 3.14 is required"
}

$candle = Resolve-WixTool 'candle.exe'
$light = Resolve-WixTool 'light.exe'
$tempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("flanker-wix-" + [guid]::NewGuid().ToString('N'))
$wixObj = Join-Path $tempRoot 'flanker.wixobj'

New-Item -ItemType Directory -Force -Path $tempRoot | Out-Null
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $artifact) | Out-Null
Remove-Item -LiteralPath $artifact -Force -ErrorAction SilentlyContinue
try {
    & $candle -nologo -arch x64 "-dVersion=$msiVersion" "-dAppPath=$app" "-dIconPath=$icon" "-dHelperPath=$helper" "-dManifestPath=$manifest" -out $wixObj $wixSource
    if ($LASTEXITCODE -ne 0) {
        throw "candle failed with exit code $LASTEXITCODE"
    }
    & $light -nologo -out $artifact $wixObj
    if ($LASTEXITCODE -ne 0) {
        throw "light failed with exit code $LASTEXITCODE"
    }
} finally {
    Remove-Item -LiteralPath $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
}

if (-not (Test-Path -LiteralPath $artifact -PathType Leaf)) {
    throw "Windows MSI was not produced: $artifact"
}
