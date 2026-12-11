# Build Deck APK without Gradle: aapt2 -> javac -> d8 -> zipalign -> apksigner, then install via adb.
$ErrorActionPreference = 'Stop'
$sdk = 'C:\tmp\android-sdk'
$bt = Get-ChildItem "$sdk\build-tools" -Directory | Select-Object -First 1 -ExpandProperty FullName
$jar = Get-ChildItem "$sdk\platforms" -Recurse -Filter android.jar | Select-Object -First 1 -ExpandProperty FullName
$adb = 'C:\tmp\platform-tools\platform-tools\adb.exe'
$app = $PSScriptRoot
$out = Join-Path $app 'build'
Remove-Item $out -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory "$out\classes", "$out\dex" | Out-Null

& "$bt\aapt2.exe" link -o "$out\base.apk" -I $jar --manifest "$app\AndroidManifest.xml"
if ($LASTEXITCODE) { throw 'aapt2 failed' }
$srcs = Get-ChildItem "$app\src" -Recurse -Filter *.java | ForEach-Object FullName
$ErrorActionPreference = 'Continue'
javac -encoding UTF-8 --release 8 -classpath $jar -nowarn -d "$out\classes" $srcs 2>&1 | Where-Object { $_ -notmatch '^Note:|warning' }
$ErrorActionPreference = 'Stop'
if ($LASTEXITCODE) { throw 'javac failed' }
$classes = Get-ChildItem "$out\classes" -Recurse -Filter *.class | ForEach-Object FullName
java -cp "$bt\lib\d8.jar" com.android.tools.r8.D8 --release --min-api 24 --lib $jar --output "$out\dex" $classes
if ($LASTEXITCODE) { throw 'd8 failed' }

Add-Type -AssemblyName System.IO.Compression.FileSystem
$zip = [System.IO.Compression.ZipFile]::Open("$out\base.apk", 'Update')
[System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, "$out\dex\classes.dex", 'classes.dex') | Out-Null
$zip.Dispose()

& "$bt\zipalign.exe" -f 4 "$out\base.apk" "$out\aligned.apk"
$ks = Join-Path $app 'debug.keystore'
if (-not (Test-Path $ks)) {
  $keytool = Get-ChildItem 'C:\Program Files\Java' -Recurse -Filter keytool.exe -Depth 3 | Select-Object -First 1 -ExpandProperty FullName
  & $keytool -genkeypair -keystore $ks -storepass android -keypass android -alias deck -keyalg RSA -validity 36500 -dname 'CN=Deck' 2>$null | Out-Null
}
java -jar "$bt\lib\apksigner.jar" sign --ks $ks --ks-pass pass:android --out "$out\deck.apk" "$out\aligned.apk"
if ($LASTEXITCODE) { throw 'apksigner failed' }
& $adb install -r "$out\deck.apk"
