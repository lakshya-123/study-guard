# End-to-end: installing this version over 1.0.0 keeps the day's counts, the settings and the study
# record, and merges this version's new default rules.
# Run from the repository root: pwsh tests/e2e/upgrade.ps1 -Previous <1.0.0 setup exe> -Setup <this setup exe>
param([Parameter(Mandatory = $true)][string]$Previous, [Parameter(Mandatory = $true)][string]$Setup)
. "$PSScriptRoot\lib.ps1" -Job upgrade
$want = (Get-Content installer\VERSION -Raw).Trim()
$z = Pick-Zone 9 15
if ($z) { Set-Zone $z }
Start-Jiggler
Build-FakeApps

$global:old = $null
Test 'U01' '1.0.0 installs, counts real use and takes a settings change' {
  Install $Previous
  Close-AppWindows
  $ver = (Get-ItemProperty 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\StudyGuard').DisplayVersion
  Assert ($ver -eq '1.0.0') "installed version $ver"
  $np = Start-Notepad
  Start-Sleep 20
  $vlc = Start-App 'vlc' 'Film - VLC media player'
  Start-Sleep 70
  Show-App $np | Out-Null
  $vlc.Proc | Stop-Process -Force
  $s = Snap
  $s.settings.examName = 'SEBI Grade A'
  $s.settings.rules = @($s.settings.rules) + @(NewRule 'site' 'stackoverflow.com/*' 'study')
  $r = PostOK '/api/settings' $s.settings
  Start-Sleep 3
  $global:old = Snap
  Assert ($old.settings.examName -eq 'SEBI Grade A') "examName $($old.settings.examName)"
  Assert ((Ms $old 'offtask') -ge 60000) "1.0.0 counted off-task $((Ms $old 'offtask')) ms"
  "1.0.0: day $($old.day), offtask $([int]((Ms $old 'offtask')/1000)) s, essential $([int]((Ms $old 'essential')/1000)) s, exam '$($old.settings.examName)'"
}

$global:new = $null
Test 'U02' "Installing $want over it keeps the day and its counts" {
  Assert $old '1.0.0 not set up'
  $data = Get-ChildItem $DataDir -Name
  Install $Setup
  Close-AppWindows
  $i = Api '/api/info'
  Assert ($i.version -eq $want) "version $($i.version), want $want"
  $global:new = Snap
  Assert ($new.day -eq $old.day) "day $($new.day) vs $($old.day)"
  foreach ($b in 'offtask', 'essential') {
    Assert ((Ms $new $b) -ge (Ms $old $b) - 2000) "$b went from $((Ms $old $b)) to $((Ms $new $b)) ms"
  }
  Assert ($new.offUsedMs -ge [long]$old.offUsedMs - 2000) "offUsedMs $($old.offUsedMs) -> $($new.offUsedMs)"
  Assert ($new.watchOnly -eq $old.watchOnly) "watchOnly $($old.watchOnly) -> $($new.watchOnly)"
  foreach ($f in $data) { Assert (Test-Path (Join-Path $DataDir $f)) "data file $f is gone" }
  "version $($i.version); day $($new.day); offtask $([int]((Ms $old 'offtask')/1000)) -> $([int]((Ms $new 'offtask')/1000)) s; data files kept"
}

Test 'U03' 'The upgrade keeps the chosen settings and merges the new default rules' {
  Assert $new 'upgrade failed'
  $st = $new.settings
  if ($new.pending) { $st = $new.pending }
  Assert ($new.settings.examName -eq 'SEBI Grade A') "examName $($new.settings.examName)"
  $so = RuleOf $st 'site' 'stackoverflow.com/*'
  Assert ($so -and $so.cat -eq 'study') "his stackoverflow rule: $(J $so)"
  $g = RuleOf $st 'site' 'google.com/search*'
  Assert ($g -and $g.cat -eq 'essential') "new google-search rule: $(J $g)"
  $h = RuleOf $st 'site' '*.thehindu.com/entertainment/*'
  Assert ($h -and $h.cat -eq 'offtask') "new thehindu entertainment rule: $(J $h)"
  Assert ($new.sentence -match 'SEBI Grade A') "pass sentence '$($new.sentence)'"
  "exam kept; stackoverflow study kept; google search + thehindu entertainment rules added; $(@($st.rules).Count) rules"
}

Test 'U04' 'After the upgrade it counts on: Notepad essential, vlc off-task' {
  $np = Start-Notepad
  Wait-Current 'essential' 'notepad' | Out-Null
  $vlc = Start-App 'vlc' 'Film 2 - VLC media player'
  Wait-Current 'offtask' 'vlc' | Out-Null
  $g = Gain 5
  $vlc.Proc | Stop-Process -Force
  Assert ($g.offtask -ge 3000) "off-task did not grow ($(GainText $g))"
  GainText $g
}

Save-Logs
Finish
