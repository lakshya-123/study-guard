# End-to-end with the test build (go build -tags sgtest): the states that take hours of real use (a full
# day with history, the hourly offline check, its 15-minute answer window) are made by the real engine
# with made-up laptop use, and Study Guard's real native windows are then checked and pressed.
# Run from the repository root: pwsh tests/e2e/hooks.ps1 -Setup <setup exe> -TestExe <StudyGuard-sgtest.exe>
param([Parameter(Mandatory = $true)][string]$Setup, [Parameter(Mandatory = $true)][string]$TestExe)
. "$PSScriptRoot\lib.ps1" -Job hooks

# An evening local time, so a full made-up day fits since 4 AM.
$z = Pick-Zone 19.5 23
if ($z) { Set-Zone $z }
Start-Jiggler
Install $Setup
Close-AppWindows
Stop-Service StudyGuardWatch -Force
Stop-Agents
Copy-Item $TestExe "$SG\StudyGuard.exe" -Force
Remove-Item "$DataDir\*" -Recurse -Force -ErrorAction SilentlyContinue
Start-Service StudyGuardWatch
$global:Base = WaitFor 90 { $b = FindBase; if ($b) { try { Invoke-RestMethod "$b/api/test/status" -TimeoutSec 3 | Out-Null; $b } catch {} } } 'the test build to answer'
Say "test build at $Base"

function TestApi([string]$op, $body) {
  if ($null -eq $body) { return Invoke-RestMethod "$Base/api/test/$op" -TimeoutSec 20 }
  Invoke-RestMethod "$Base/api/test/$op" -Method Post -Body ($body | ConvertTo-Json -Compress) -ContentType 'application/json' -TimeoutSec 30
}
function Scenario([string]$name, [switch]$Paused) {
  $r = TestApi 'scenario' @{ name = $name }
  $st = WaitFor 120 { $x = TestApi 'status' $null; $global:Seen = "$($x.state) $($x.error)"; if ($x.id -eq $r.id -and $x.state -in 'done', 'error') { $x } } "scenario $name"
  if ($st.state -ne 'done') { throw "scenario $name failed: $($st.error)" }
  if (-not $Paused) { WaitFor 20 { (ApiGet '/api/snap').Status -eq 200 } 'counting after the scenario' | Out-Null }
  Start-Sleep 2
  Say "scenario $name ready ($($st.ticks) ticks$(if ($st.note) { "; $($st.note)" }))"
}

Test 'H01' 'The test build answers its test hooks (the release build has none: checked in the build job)' {
  $rel = ApiGet '/api/test/status'
  Assert ($rel.Status -eq 200) "test build: /api/test/status answered $($rel.Status)"
  $raw = (Invoke-WebRequest "$Base/api/test/scenarios" -TimeoutSec 20).Content
  $names = @(($raw | ConvertFrom-Json) | ForEach-Object { $_ } | ForEach-Object { $_.name })
  Assert ($names.Count -ge 10) "scenarios: $($names -join ',') (answer: $($raw.Substring(0, [math]::Min(300, $raw.Length))))"
  "$($names.Count) scenarios"
}

Test 'H02' 'A full day: the numbers agree everywhere and are floored the one way' {
  Scenario 'normal-day'
  $s = Snap
  Assert ($s.offUsedMs -eq (Ms $s 'offtask') + (Ms $s 'untracked')) "offUsedMs $($s.offUsedMs) vs offtask+untracked $((Ms $s 'offtask') + (Ms $s 'untracked'))"
  Assert ($s.studyMin -eq (FloorMin (Ms $s 'study'))) "studyMin $($s.studyMin) vs floor $(FloorMin (Ms $s 'study'))"
  Assert ($s.offUsedMin -eq (FloorMin $s.offUsedMs)) "offUsedMin $($s.offUsedMin) vs floor $(FloorMin $s.offUsedMs)"
  Assert ($s.offLeftMin -eq [math]::Max(0, $s.limitMin - $s.offUsedMin)) "offLeftMin $($s.offLeftMin)"
  Assert ($s.studyMin -ge 240 -and $s.offUsedMin -ge 10) "studyMin $($s.studyMin) offUsedMin $($s.offUsedMin): not a full day"
  $w = Week 7
  Assert ($w.Count -eq 7) "week has $($w.Count) days"
  $t = $w[-1]
  Assert ($t.day -eq $s.day -and $t.studyMin -eq $s.studyMin -and $t.offUsedMin -eq $s.offUsedMin) "today in the week: $(J $t) vs studyMin $($s.studyMin) offUsedMin $($s.offUsedMin)"
  $bad = @()
  foreach ($d in $w[0..5]) {
    if (-not $d.saved) { continue }
    $study = [long]$d.ms.study; $off = [long]$d.ms.offtask + [long]$d.ms.untracked
    if ($d.studyMin -ne (FloorMin $study)) { $bad += "$($d.day) studyMin $($d.studyMin) vs floor($study)" }
    if ($d.offUsedMin -ne (FloorMin $off)) { $bad += "$($d.day) offUsedMin $($d.offUsedMin) vs floor($off)" }
    $pd = Api "/api/day?d=$($d.day)"
    $seg = 0; foreach ($g in @($pd.segments)) { if ($g.b -eq 'study') { $seg += [long]$g.ms } }
    if (-not @($pd.segments).Count) { $bad += "$($d.day) has no segments" }
    elseif ([math]::Abs($seg - [long]$pd.ms.study) -gt 1000) { $bad += "$($d.day) study segments sum to $seg ms vs ms.study $($pd.ms.study)" }
  }
  if ($bad.Count) { Bug ($bad -join '; ') }
  $rows = ApiList '/api/review'
  Assert ($rows.Count -ge 5) "review has $($rows.Count) rows"
  "today study $($s.studyMin) min, off-task $($s.offUsedMin) of $($s.limitMin) (untracked $([int]((Ms $s 'untracked')/60000)) min); week of $($w.Count) days agrees; review $($rows.Count) rows"
}

Test 'H03' 'Near the limit the tray turns "near"' {
  Scenario 'near-limit'
  $s = Snap
  Assert ($s.offLeftMin -le 10 -and $s.offLeftMin -gt 0) "offLeftMin $($s.offLeftMin)"
  TestApi 'fg' @{ fg = 'essential' } | Out-Null
  $st = WaitFor 10 { $x = TestApi 'state' $null; $global:Seen = $x.tray; if ($x.tray -eq 'near') { $x } } 'the near tray icon'
  # The tooltip words the numbers as the menu and Today do: "Off-task 24 of 30 min used".
  Assert ($st.tip -match "Off-task $($s.offUsedMin) of $($s.limitMin) min used" -and $st.tip -notmatch 'off-task left') "tip '$($st.tip)'"
  "offLeft $($s.offLeftMin) min; tray '$($st.tray)' tip '$($st.tip)'"
}

Test 'H04' 'At the limit an off-task program gets the real block window; the block info says until 4 AM' {
  Scenario 'blocked'
  TestApi 'fg' @{ fg = 'offtask-app' } | Out-Null
  $o = WaitFor 15 { $global:Seen = OverlayLabels; Overlay 'Open Study Guard' } 'the block window'
  $b = Api '/api/block'
  Assert ($b.reason -eq 'limit' -and (Plain $b.endsText) -eq 'until 4 AM') "block info $(J $b)"
  $st = TestApi 'state' $null
  Assert ($st.tray -eq 'block') "tray '$($st.tray)'"
  TestApi 'fg' @{ fg = 'study' } | Out-Null
  WaitFor 15 { -not (Overlay 'Open Study Guard') } 'the block window to go with study in front' | Out-Null
  "window [$($o.Labels)]; $(J $b); tray block; gone with study in front"
}

Test 'H05' 'The hourly offline check: its window asks, and "Still studying" answers it' {
  Scenario 'offline-check'
  $s = Snap
  Assert ($s.offline.active -and $s.offline.checkShown) "offline $(J $s.offline)"
  $by = T $s.offlineAnswerBy
  $left = ($by - [DateTime]::UtcNow).TotalMinutes
  Assert ($left -gt 5 -and $left -le 15.1) "answer within $left min"
  $o = WaitFor 15 { $global:Seen = OverlayLabels; Overlay 'Yes, still studying' } 'the offline check window'
  Assert ($o.Labels -match 'No, I stopped') "check buttons [$($o.Labels)]"
  $f1 = (Snap).offlineElapsedSec; Start-Sleep -Seconds 5; $f2 = (Snap).offlineElapsedSec
  Assert ($f2 -eq $f1) "offline time kept counting while the check waits ($f1 -> $f2 s)"
  PressButton 'Yes, still studying' '^Yes, still studying$' | Out-Null
  $a = WaitFor 15 { $x = Snap; if ($x.offline -and -not $x.offline.checkShown) { $x } } 'the check to be answered'
  $next = ((T $a.offline.nextCheck) - [DateTime]::UtcNow).TotalMinutes
  Assert ($next -ge 44) "next check in $next min"
  $a = Wait-Current 'study' '^Offline study$' 10
  "answer-by in $([int]$left) min; pressed Yes, still studying; elapsed frozen at $f1 s while waiting; next check in $([int]$next) min; $(Cur $a)"
}

Test 'H05b' 'The offline check: "No, I stopped" ends offline study and keeps the time up to the check' {
  Scenario 'offline-check'
  $s = Snap
  Assert ($s.offline.active -and $s.offline.checkShown) "offline $(J $s.offline)"
  $kept = $s.offlineElapsedSec
  PressButton 'No, I stopped' '^No, I stopped$' | Out-Null
  $a = WaitFor 15 { $x = Snap; $global:Seen = "offline=$(J $x.offline)"; if (-not $x.offline -or -not $x.offline.active) { $x } } 'offline study to stop'
  $g = Gain 10
  Assert ($g.study -le 500) "study still grows ($(GainText $g))"
  Assert (-not (Overlay 'still studying')) 'the check window is still up'
  "stopped; time at the check $kept s; $(Cur $a)"
}

Test 'H06' 'Offline check with no answer: offline study stops and stops counting' {
  Scenario 'offline-check'
  $s = Snap
  $by = T $s.offlineAnswerBy
  Assert $by 'no answer-by time'
  $wait = ($by - [DateTime]::UtcNow).TotalSeconds + 20
  Say "waiting $([int]$wait) s for the check to expire, unanswered"
  Start-Sleep -Seconds ([math]::Max(0, $wait))
  $a = WaitFor 60 { $x = Snap; $global:Seen = "offline=$(J $x.offline) $(Cur $x)"; if (-not $x.offline -or -not $x.offline.active) { $x } } 'offline study to stop'
  Assert ($a.current.bucket -eq 'away') "$(Cur $a)"
  Assert (@($a.events) -match 'offline study stopped: no answer to the check') "events: $(@($a.events)[-3..-1] -join ' | ')"
  $g = Gain 10
  Assert ($g.study -le 500) "study still grows ($(GainText $g))"
  Assert (-not (Overlay 'Still studying')) 'the check window is still up'
  "stopped at $($a.now); $(Cur $a); study +$($g.study) ms in 10 s"
}

Test 'H07' 'Away prompt: "No, I was on a break" keeps it as a break' {
  Scenario 'away-prompt'
  $s = Snap
  Assert $s.prompt 'no prompt'
  $o = WaitFor 15 { $global:Seen = OverlayLabels; Overlay 'Yes, I was studying' } 'the away window'
  PressButton 'Yes, I was studying' '^No' | Out-Null
  $a = WaitFor 15 { $x = Snap; if (-not $x.prompt) { $x } } 'the prompt to be answered'
  Assert ([math]::Abs((Ms $a 'study') - (Ms $s 'study')) -lt 10000) "study changed $((Ms $s 'study')) -> $((Ms $a 'study'))"
  Assert ([math]::Abs([long]$a.offUsedMs - [long]$s.offUsedMs) -lt 5000) 'off-task changed'
  "prompt $([int]($s.prompt.ms/60000)) min; No: study and off-task unchanged"
}

Test 'H08' 'An open pass counts down and closes the block; the tray shows it' {
  Scenario 'pass-open'
  $s = Snap
  Assert ($s.passLeftSec -gt 60 -and $s.passLeftSec -le 300 -and -not $s.blocking) "passLeftSec $($s.passLeftSec) blocking $($s.blocking)"
  Start-Sleep 3
  $s2 = Snap
  Assert ($s2.passLeftSec -lt $s.passLeftSec) "passLeftSec $($s.passLeftSec) -> $($s2.passLeftSec)"
  $st = TestApi 'state' $null
  # "Pass 3:57 left": the countdown has no leading zero.
  Assert ($st.tray -eq 'pass' -and $st.tip -match 'Pass [0-5]:\d\d left' -and $st.tip -notmatch 'Pass 0\d:') "tray '$($st.tray)' tip '$($st.tip)'"
  "passLeftSec $($s.passLeftSec) -> $($s2.passLeftSec); tray '$($st.tray)' tip '$($st.tip)'"
}

Test 'H09' 'Paused while another account holds the data: the screens say so (503)' {
  Scenario 'paused' -Paused
  $r = WaitFor 30 { $x = ApiGet '/api/snap'; $global:Seen = $x.Status; if ($x.Status -eq 503) { $x } } '/api/snap to answer 503'
  Assert ($r.Status -eq 503 -and $r.Body.error -match '^Another account on this laptop is using Study Guard') "$($r.Status) $(J $r.Body)"
  "503: $($r.Body.error)"
}

Save-Logs
Finish
