param(
    [string]$Path = $env:INSTALLER_ARTIFACT
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if ([string]::IsNullOrWhiteSpace($Path)) {
    throw 'artifact path is required (pass -Path or set INSTALLER_ARTIFACT)'
}
if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
    throw "artifact does not exist: $Path"
}

$certificatePath = $env:WINDOWS_CERTIFICATE_PATH
$certificatePassword = $env:WINDOWS_CERTIFICATE_PASSWORD
if ([string]::IsNullOrWhiteSpace($certificatePath) -or -not (Test-Path -LiteralPath $certificatePath -PathType Leaf)) {
    throw 'WINDOWS_CERTIFICATE_PATH is required and must point to the decoded PFX file'
}
if ([string]::IsNullOrWhiteSpace($certificatePassword)) {
    throw 'WINDOWS_CERTIFICATE_PASSWORD is required'
}

$signTool = $null
$command = Get-Command signtool.exe -ErrorAction SilentlyContinue
if ($null -ne $command) {
    $signTool = $command.Source
}
if (-not $signTool) {
    $roots = @()
    if (${env:ProgramFiles(x86)}) {
        $roots += Join-Path ${env:ProgramFiles(x86)} 'Windows Kits\10\bin'
    }
    if ($env:ProgramFiles) {
        $roots += Join-Path $env:ProgramFiles 'Windows Kits\10\bin'
    }
    foreach ($root in $roots) {
        if (-not (Test-Path -LiteralPath $root -PathType Container)) {
            continue
        }
        $candidate = Get-ChildItem -LiteralPath $root -Filter signtool.exe -Recurse -ErrorAction SilentlyContinue |
            Where-Object { $_.FullName -like '*\x64\signtool.exe' } |
            Sort-Object FullName -Descending |
            Select-Object -First 1
        if ($null -ne $candidate) {
            $signTool = $candidate.FullName
            break
        }
    }
}
if (-not $signTool) {
    throw 'signtool.exe was not found in PATH or Windows Kits'
}

& $signTool sign /fd SHA256 /td SHA256 /tr 'http://timestamp.digicert.com' /f $certificatePath /p $certificatePassword /d 'Flanker' $Path
if ($LASTEXITCODE -ne 0) {
    throw "signtool failed with exit code $LASTEXITCODE"
}

$signature = Get-AuthenticodeSignature -LiteralPath $Path
if ($signature.Status -ne 'Valid') {
    throw "Authenticode verification failed for ${Path}: $($signature.Status)"
}
