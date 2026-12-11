# Debloat theo dot an toan: go -> reboot -> kiem tra crash -> (crash thi cai lai ca dot) -> goi tu quay lai thi tat.
# Dung: .\debloat.ps1 -Name A -Packages 'pkg1','pkg2'
param([string]$Name, [string[]]$Packages)
$adb = 'C:\tmp\platform-tools\platform-tools\adb.exe'
$log = Join-Path $PSScriptRoot 'removed-packages.txt'

function Wait-Boot {
  & $adb wait-for-device
  for ($i = 0; $i -lt 90; $i++) { if ((& $adb shell getprop sys.boot_completed 2>$null) -match '1') { return $true }; Start-Sleep 2 }
  return $false
}
function Restore-All($pkgs) {
  foreach ($p in $pkgs) {
    for ($t = 0; $t -lt 100; $t++) {
      $r = & $adb shell pm install-existing $p 2>&1 | Out-String
      if ($r -match 'installed for user') { break }; Start-Sleep -Milliseconds 300
    }
  }
}

$removed = @()
foreach ($p in $Packages) {
  $r = & $adb shell pm uninstall --user 0 $p 2>&1 | Out-String
  if ($r -match 'Success') { $removed += $p } else { "[$Name] khong go duoc $p -> tat"; & $adb shell pm disable-user --user 0 $p | Out-Null }
}
"[$Name] da go $($removed.Count)/$($Packages.Count), reboot..."
& $adb logcat -b crash -c
& $adb reboot
Start-Sleep 10
$booted = Wait-Boot
Start-Sleep 45
$crash = & $adb logcat -d -b crash 2>$null | Select-String 'FATAL EXCEPTION IN SYSTEM PROCESS|connot find system app'
if (-not $booted -or $crash) {
  "[$Name] LOI: $($crash | Select-Object -First 2) -> cai lai ca dot"
  Restore-All $removed
  & $adb reboot
  exit 1
}
$installed = & $adb shell pm list packages | ForEach-Object { $_ -replace 'package:', '' }
foreach ($p in $removed) {
  if ($installed -contains $p) { "[$Name] $p tu cai lai -> tat"; & $adb shell pm disable-user --user 0 $p | Out-Null }
  else { Add-Content $log $p }
}
"[$Name] OK, may khoi dong binh thuong"
