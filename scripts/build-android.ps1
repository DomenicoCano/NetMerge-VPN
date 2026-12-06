# Builds NetMerge-VPN-Android.apk (Go NDK bridge + Xray-core + Jetpack Compose UI)
# and copies the signed release APK to dist\ and the Desktop.
param(
    [string]$Version = '1.1.0',
    [switch]$IncludeX86_64 = $false,
    [switch]$CopyToDesktop = $true
)
$ErrorActionPreference = 'Stop'
$RepoRoot = Split-Path $PSScriptRoot -Parent
$AndroidDir = Join-Path $RepoRoot 'android'
Set-Location $RepoRoot

function Invoke-Native {
    param([string]$What, [scriptblock]$Cmd)
    & $Cmd
    if ($LASTEXITCODE -ne 0) { throw "$What failed (exit $LASTEXITCODE)" }
}

function ConvertTo-PropertiesEscapedPath {
    param([string]$RawPath)
    $sb = [System.Text.StringBuilder]::new()
    foreach ($ch in $RawPath.ToCharArray()) {
        $code = [int]$ch
        if ($ch -eq '\') { [void]$sb.Append('\\') }
        elseif ($ch -eq ':') { [void]$sb.Append('\:') }
        elseif ($code -gt 127) { [void]$sb.Append(('\u{0:X4}' -f $code)) }
        else { [void]$sb.Append($ch) }
    }
    return $sb.ToString()
}

# 1. Discover toolchain
$jdk = Get-ChildItem 'C:\Program Files\Eclipse Adoptium\jdk-21*' -Directory -ErrorAction SilentlyContinue |
    Select-Object -First 1 -ExpandProperty FullName
if (-not $jdk) { throw 'JDK 21 not found under C:\Program Files\Eclipse Adoptium' }
$env:JAVA_HOME = $jdk
$env:PATH = "$jdk\bin;C:\Program Files\Go\bin;$env:USERPROFILE\go\bin;$env:PATH"

$sdk = if ($env:ANDROID_HOME -and (Test-Path $env:ANDROID_HOME)) { $env:ANDROID_HOME } else { Join-Path $env:LOCALAPPDATA 'Android\Sdk' }
if (-not (Test-Path $sdk)) { throw "Android SDK not found at $sdk" }
$env:ANDROID_HOME = $sdk
$env:ANDROID_SDK_ROOT = $sdk

$ndkDir = Get-ChildItem (Join-Path $sdk 'ndk') -Directory | Sort-Object Name -Descending | Select-Object -First 1 -ExpandProperty FullName
if (-not $ndkDir) { throw "Android NDK not found under $sdk\ndk" }
$ndkBin = Join-Path $ndkDir 'toolchains\llvm\prebuilt\windows-x86_64\bin'

$gradleBat = Get-ChildItem (Join-Path $env:USERPROFILE '.gradle\wrapper\dists') -Recurse -Filter 'gradle.bat' |
    Sort-Object FullName -Descending | Select-Object -First 1 -ExpandProperty FullName
if (-not $gradleBat) { throw 'Cached Gradle binary (gradle.bat) not found' }

# Write ISO-8859-1 safe local.properties
$escapedSdk = ConvertTo-PropertiesEscapedPath $sdk
"sdk.dir=$escapedSdk" | Set-Content (Join-Path $AndroidDir 'local.properties') -Encoding ASCII

# Copy official NetMerge launcher icons from repo assets
$iconMap = @{
    '48x48'   = 'mipmap-mdpi'
    '64x64'   = 'mipmap-hdpi'
    '128x128' = 'mipmap-xhdpi'
    '256x256' = 'mipmap-xxhdpi'
    '512x512' = 'mipmap-xxxhdpi'
}
foreach ($entry in $iconMap.GetEnumerator()) {
    $srcIcon = Join-Path $RepoRoot "packaging\icons\hicolor\$($entry.Key)\apps\net-merge.png"
    if (Test-Path $srcIcon) {
        $dstDir = Join-Path $AndroidDir "app\src\main\res\$($entry.Value)"
        New-Item -ItemType Directory -Force $dstDir | Out-Null
        Copy-Item $srcIcon (Join-Path $dstDir 'ic_launcher.png') -Force
    }
}

# 2. Run pure-Go unit tests on bridge
$env:CGO_ENABLED = '0'
$env:GOTOOLCHAIN = 'auto'
Invoke-Native 'go test ./android/gobridge' { go test -count=1 ./android/gobridge }

# 3. Cross-compile libnetmerge.so with privacy-safe path remapping and 16KB ELF alignment
$abis = @(
    @{ Abi = 'arm64-v8a'; GoArch = 'arm64'; Target = 'aarch64-linux-android29'; CC = 'aarch64-linux-android29-clang.cmd'; CXX = 'aarch64-linux-android29-clang++.cmd' }
)
if ($IncludeX86_64) {
    $abis += @{ Abi = 'x86_64'; GoArch = 'amd64'; Target = 'x86_64-linux-android29'; CC = 'x86_64-linux-android29-clang.cmd'; CXX = 'x86_64-linux-android29-clang++.cmd' }
}

$env:CGO_ENABLED = '1'
$env:GOOS = 'android'
foreach ($a in $abis) {
    $outDir = Join-Path $AndroidDir "app\src\main\jniLibs\$($a.Abi)"
    New-Item -ItemType Directory -Force $outDir | Out-Null
    $soPath = Join-Path $outDir 'libnetmerge.so'

    $env:GOARCH = $a.GoArch
    $env:CC = Join-Path $ndkBin $a.CC
    $env:CXX = Join-Path $ndkBin $a.CXX
    $env:CGO_CFLAGS = "-g0 -ffile-prefix-map=$env:USERPROFILE=/builder"
    $env:CGO_LDFLAGS = "-Wl,-z,max-page-size=16384 -Wl,-soname,libnetmerge.so"

    Write-Host "Building libnetmerge.so for $($a.Abi)..."
    Invoke-Native "go build $($a.Abi)" {
        go build -trimpath -ldflags="-checklinkname=0 -s -w -buildid=" -buildmode=c-shared -o $soPath ./android/gobridge/cmd
    }
    Remove-Item (Join-Path $outDir 'libnetmerge.h') -ErrorAction SilentlyContinue
}
$env:GOOS = ''
$env:GOARCH = ''
$env:CC = ''
$env:CXX = ''
$env:CGO_CFLAGS = ''
$env:CGO_LDFLAGS = ''
$env:CGO_ENABLED = '0'

# 4. Ensure persistent release keystore on Desktop (outside git)
$desktop = [Environment]::GetFolderPath('Desktop')
$ksPath = Join-Path $desktop 'NetMerge-VPN-android-key.jks'
$ksInfo = Join-Path $desktop 'NetMerge-VPN-android-key.txt'
$ksAlias = 'netmerge'
$ksPass = $null

if (Test-Path $ksInfo) {
    $line = Get-Content $ksInfo | Where-Object { $_ -like 'PASSWORD=*' } | Select-Object -First 1
    if ($line) { $ksPass = $line.Substring('PASSWORD='.Length).Trim() }
}
if (-not (Test-Path $ksPath)) {
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    $bytes = New-Object byte[] 18
    $rng.GetBytes($bytes)
    $ksPass = [Convert]::ToBase64String($bytes).Replace('+','A').Replace('/','B').Replace('=','')
    Invoke-Native 'keytool generate keystore' {
        keytool -genkeypair -v -keystore $ksPath -storetype PKCS12 -alias $ksAlias -keyalg RSA -keysize 2048 -validity 10000 -storepass $ksPass -keypass $ksPass -dname "CN=NetMerge VPN, O=NetMerge Contributors, C=RU"
    }
    @(
        "KEYSTORE=$ksPath"
        "ALIAS=$ksAlias"
        "PASSWORD=$ksPass"
        "NOTE=Keep this key safe! Updates to NetMerge-VPN-Android.apk require the same signing key."
    ) | Set-Content $ksInfo -Encoding UTF8
    Write-Host "Generated persistent signing key on Desktop: $ksPath"
}
if (-not $ksPass) { throw "Keystore exists at $ksPath but password was not found in $ksInfo" }

$env:NETMERGE_KEYSTORE_PATH = $ksPath
$env:NETMERGE_KEYSTORE_PASS = $ksPass
$env:NETMERGE_KEY_ALIAS = $ksAlias
$env:NETMERGE_VERSION_NAME = $Version

# 5. Build and test Android app via Gradle
Push-Location $AndroidDir
try {
    Invoke-Native 'Gradle assembleRelease' {
        & $gradleBat --no-daemon assembleRelease
    }
} finally {
    Pop-Location
}

$apkBuilt = Join-Path $AndroidDir 'app\build\outputs\apk\release\app-release.apk'
if (-not (Test-Path $apkBuilt)) { throw "Release APK not produced at $apkBuilt" }

$apksigner = Join-Path $sdk 'build-tools\36.0.0\apksigner.bat'
if (Test-Path $apksigner) {
    Invoke-Native 'apksigner verify' { & $apksigner verify --print-certs $apkBuilt }
}

New-Item -ItemType Directory -Force (Join-Path $RepoRoot 'dist') | Out-Null
$distApk = Join-Path $RepoRoot 'dist\NetMerge-VPN-Android.apk'
Copy-Item $apkBuilt $distApk -Force
$hash = (Get-FileHash $distApk -Algorithm SHA256).Hash
$sizeMB = (Get-Item $distApk).Length / 1MB
Write-Host ("Built APK: {0} ({1:N2} MB) SHA256={2}" -f $distApk, $sizeMB, $hash)

if ($CopyToDesktop) {
    $destApk = Join-Path $desktop 'NetMerge-VPN-Android.apk'
    Copy-Item $distApk $destApk -Force
    $destHash = (Get-FileHash $destApk -Algorithm SHA256).Hash
    Write-Host ("Copied to Desktop: {0} SHA256={1}" -f $destApk, $destHash)
}
