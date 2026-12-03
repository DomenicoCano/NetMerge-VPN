# Builds a single self-contained Windows GUI executable (NetMerge-VPN.exe)
# with embedded signed wintun.dll and WebView2 dashboard, and optionally copies it to the Desktop.
param(
    [string]$Version = '1.0.0',
    [switch]$CopyToDesktop = $true
)
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot -Parent)

$env:PATH = "C:\Program Files\Go\bin;$env:USERPROFILE\go\bin;$env:PATH"
$env:CGO_ENABLED = '0'
$env:GOTOOLCHAIN = 'auto'

function Invoke-Native {
    param([string]$What, [scriptblock]$Cmd)
    & $Cmd
    if ($LASTEXITCODE -ne 0) { throw "$What failed (exit $LASTEXITCODE)" }
}

if ($Version -notmatch '^\d+\.\d+\.\d+$') { throw "Version must look like 1.0.0, got '$Version'" }

New-Item -ItemType Directory -Force dist | Out-Null
if (-not (Test-Path 'internal\tun\embed\wintun.dll')) {
    & "$PSScriptRoot\fetch-wintun.ps1" -OutDir 'internal\tun\embed'
}

Invoke-Native 'go mod tidy' { go mod tidy }
Invoke-Native 'go vet'      { go vet ./... }
Invoke-Native 'go test'     { go test ./... }

# Embed icon, version metadata, and manifest (asInvoker so _ui/CLI commands work; tray self-elevates via UAC).
Invoke-Native 'resources NetMerge-VPN.exe' {
    go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 --out cmd\net-merge\rsrc --icon packaging\icons\hicolor\256x256\apps\net-merge.png --manifest cli --product-name "NetMerge VPN Edition" --file-description "NetMerge VPN Multi-WAN Balancer" --original-filename "NetMerge-VPN.exe" --product-version $Version --file-version $Version --copyright "net-merge contributors"
}

try {
    Invoke-Native 'build NetMerge-VPN.exe' {
        go build -trimpath -ldflags "-s -w -H=windowsgui -X main.defaultCmd=tray -X main.version=$Version" -o dist\NetMerge-VPN.exe .\cmd\net-merge
    }
} finally {
    Remove-Item cmd\net-merge\rsrc_windows_amd64.syso -ErrorAction SilentlyContinue
}

$outExe = Resolve-Path 'dist\NetMerge-VPN.exe'
$hash = (Get-FileHash $outExe -Algorithm SHA256).Hash
$sizeMB = (Get-Item $outExe).Length / 1MB
Write-Host ("Built: {0} ({1:N2} MB) SHA256={2}" -f $outExe, $sizeMB, $hash)

if ($CopyToDesktop) {
    $desktop = [Environment]::GetFolderPath('Desktop')
    $dest = Join-Path $desktop 'NetMerge-VPN.exe'
    Copy-Item $outExe $dest -Force
    $destHash = (Get-FileHash $dest -Algorithm SHA256).Hash
    Write-Host ("Copied to Desktop: {0} SHA256={1}" -f $dest, $destHash)
}
