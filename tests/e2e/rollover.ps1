# End-to-end: settings now and tomorrow, the day rollover at 4 AM, the away prompt and the pause while
# another account counts, with the real release build. The runner's time zone is set so the laptop's
# local time is just before 4:00 AM when Study Guard is installed: the real clock crosses 4:00 AM.
# Run from the repository root on a Windows runner: pwsh tests/e2e/rollover.ps1 -Setup <setup exe>
param([Parameter(Mandatory = $true)][string]$Setup)
. "$PSScriptRoot\lib.ps1" -Job rollover

# Local time 03:05-03:52 at install, as late as can be (the wait for 4 AM is the job's longest part).
# Zone offsets can be a whole hour apart (no zone sits between UTC+1 and UTC+2), so the window is 47
# minutes and the script waits for a zone to come into it.
$z = $null
$t0 = Get-Date
while (-not ($z = Pick-Zone (3 + 5 / 60) (3 + 52 / 60) -Latest)) {
  if (((Get-Date) - $t0).TotalMinutes -gt 20) { break }
  Start-Sleep -Seconds 20
}
if (-not $z) {
  Record $false 'R00' 'A time zone with local time just before 4:00 AM' "none found for UTC $([DateTime]::UtcNow.ToString('HH:mm'))"
  Finish
}
Set-Zone $z
function LocalNow { [TimeZoneInfo]::ConvertTimeFromUtc([DateTime]::UtcNow, $z) }
function MinTo4 { $n = LocalNow; ($n.Date.AddHours(4) - $n).TotalMinutes }
Start-Jiggler
Build-FakeApps
Install $Setup
Close-AppWindows
$global:np = Start-Notepad
$day1 = (LocalNow).Date.AddDays(-1).ToString('yyyy-MM-dd')
$day2 = (LocalNow).Date.ToString('yyyy-MM-dd')
Say "local $(LocalNow), $([int](MinTo4)) min to 4:00 AM; day before 4 AM should be $day1, after $day2"

Test 'R01' 'Before 4:00 AM the day is still yesterday''s date, on the watch-only first day' {
  $s = Snap
  Assert ($s.day -eq $day1) "day $($s.day), want $day1 (local $(LocalNow))"
  Assert $s.watchOnly 'not watch-only'
  "day $($s.day) at local $((LocalNow).ToString('HH:mm')), watch-only"
}

Test 'R02' 'Watch-only day: settings apply at once' {
  $st = EditSettings { param($x) $x.limitMin = 20; $x.passesPerDay = 3; $x.idleMin = 3 }
  Assert (-not $st.pending) "pending: $(J $st.pending)"
  Assert ($st.active.limitMin -eq 20 -and $st.active.passesPerDay -eq 3) "active limit $($st.active.limitMin) passes $($st.active.passesPerDay)"
  'limit 20, passes 3, idle 3 min: active at once'
}

Test 'R03' 'After blocking starts: stricter settings apply now, looser ones from the next day' {
  PostOK '/api/enforce-now' $null | Out-Null
  WaitFor 10 { -not (Snap).watchOnly } 'watch-only to end' | Out-Null
  $st = EditSettings { param($x) $x.limitMin = 15; $x.idleMin = 1 }
  Assert ($st.active.limitMin -eq 15 -and $st.active.idleMin -eq 1) "stricter not applied: limit $($st.active.limitMin) idle $($st.active.idleMin)"
  $st = EditSettings { param($x) $x.limitMin = 25; $x.passesPerDay = 4; $x.passWaitSec = 120; AddRule $x 'site' 'example.org/*' 'study' }
  Assert ($st.active.limitMin -eq 15 -and $st.active.passesPerDay -eq 3) "looser applied now: limit $($st.active.limitMin) passes $($st.active.passesPerDay)"
  Assert ($st.active.passWaitSec -eq 120) "a longer pass wait is stricter and applies now: $($st.active.passWaitSec)"
  Assert ($st.pending.limitMin -eq 25 -and $st.pending.passesPerDay -eq 4) "pending $(J $st.pending)"
  Assert ($st.pendingFromDay -eq $day2) "pendingFromDay $($st.pendingFromDay), want $day2"
  $ra = RuleOf $st.active 'site' 'example.org/*'
  Assert (-not $ra -or -not $ra.enabled) "new study rule on today: $(J $ra)"
  "limit 15 and idle 1 now; limit 25, passes 4 and example.org study from $($st.pendingFromDay); pass wait 120 s now"
}

Test 'R04' 'Off-task time and a mark before 4:00 AM' {
  $vlc = Start-App 'vlc' 'Cricket - VLC media player'
  Wait-Current 'offtask' 'vlc' | Out-Null
  $left = MinTo4
  $sec = [math]::Min(75, [math]::Max(5, ($left - 1.5) * 60))
  Start-Sleep -Seconds $sec
  Show-App $np | Out-Null
  $vlc.Proc | Stop-Process -Force
  $m = PostOK '/api/mark' @{ host = 'stackoverflow.com'; study = $true }
  $s = Snap
  Assert ($s.offUsedMs -ge ($sec - 5) * 1000) "offUsedMs $($s.offUsedMs) after $sec s of vlc"
  Assert ($s.marksLeft -eq 2) "marksLeft $($s.marksLeft)"
  $global:before = $s
  "off-task $([int]($s.offUsedMs/1000)) s, marks left $($s.marksLeft), local $((LocalNow).ToString('HH:mm:ss'))"
}

# Wait for 4:00:40 AM local time, with the laptop in use (Notepad in front).
$left = MinTo4
if ($left -gt -0.7) {
  Say "waiting $([int](($left + 0.7) * 60)) s for 4:00 AM"
  while ((MinTo4) -gt -0.7) { Show-App $np | Out-Null; Start-Sleep -Seconds 15 }
}
Say "local $(LocalNow)"

Test 'R05' 'At 4:00 AM a new day starts: counts, passes and marks reset; watch-only stays off' {
  $s = WaitFor 60 { $x = Snap; $global:Seen = "day $($x.day)"; if ($x.day -eq $day2) { $x } } "the day to become $day2"
  Assert ($s.offUsedMs -lt 60000) "offUsedMs $($s.offUsedMs) not reset"
  Assert ($s.passesUsed -eq 0) "passesUsed $($s.passesUsed)"
  Assert ($s.marksLeft -eq 3 -and @($s.marked).Count -eq 0) "marksLeft $($s.marksLeft) marked $(@($s.marked) -join ',')"
  Assert (-not $s.watchOnly) 'the second day is watch-only'
  Assert (-not $s.blocking) "blocking at the start of the day ($($s.blockReason))"
  "day $($s.day): offUsed $([int]($s.offUsedMs/1000)) s, passes 0, marks left 3, watch-only off"
}

Test 'R06' 'At 4:00 AM the looser settings chosen yesterday take effect, and the mark counts as study' {
  $s = Snap
  Assert (-not $s.pending) "still pending: $(J $s.pending)"
  Assert ($s.settings.limitMin -eq 25 -and $s.settings.passesPerDay -eq 4 -and $s.limitMin -eq 25) "limit $($s.settings.limitMin)/$($s.limitMin) passes $($s.settings.passesPerDay)"
  $r = RuleOf $s.settings 'site' 'example.org/*'
  Assert ($r -and $r.enabled -and $r.cat -eq 'study') "example.org rule: $(J $r)"
  $m = RuleOf $s.settings 'site' 'stackoverflow.com/*'
  Assert ($m -and $m.enabled -and $m.cat -eq 'study') "marked stackoverflow.com rule: $(J $m)"
  "limit 25, passes 4, example.org and stackoverflow.com study"
}

Test 'R07' 'Yesterday is saved: week and day views agree, floored to whole minutes' {
  $w = Week 3
  $y = $w | Where-Object day -eq $day1 | Select-Object -First 1
  Assert $y "no week row for $day1 ($(($w | ForEach-Object day) -join ','))"
  $d = Api "/api/day?d=$day1"
  $dms = $d.ms
  if (-not $dms -and $d.day) { $dms = $d.day.ms }
  Assert $dms "no ms in /api/day ($((J $d).Substring(0, [math]::Min(300, (J $d).Length))))"
  $study = [long]$dms.study
  $off = [long]$dms.offtask + [long]$dms.untracked
  Assert ($y.studyMin -eq (FloorMin $study)) "week studyMin $($y.studyMin) vs floor(day study $study ms)"
  Assert ($y.offUsedMin -eq (FloorMin $off)) "week offUsedMin $($y.offUsedMin) vs floor(day offtask+untracked $off ms)"
  Assert ($y.offUsedMin -ge (FloorMin $before.offUsedMs)) "saved offUsedMin $($y.offUsedMin) < $(FloorMin $before.offUsedMs) seen before 4 AM"
  "$day1 saved: study $($y.studyMin) min, off-task $($y.offUsedMin) min (= day view)"
}

Test 'R08' 'Away: after time away from the laptop the "Were you studying?" window asks, and Yes counts it as study' {
  Show-App $np | Out-Null
  Wait-Current 'essential' 'notepad' | Out-Null
  Pause-Input
  Say 'no input for 6 min 30 s'
  $t0 = Get-Date
  $awaySeen = $false
  while (((Get-Date) - $t0).TotalSeconds -lt 390) { Start-Sleep 15; $x = Snap; if ($x.current.bucket -eq 'away') { $awaySeen = $true } }
  $a = Snap
  Assert $awaySeen "never counted away (idle $([E2E]::IdleMs()) ms, $(Cur $a))"
  Resume-Input
  Show-App $np | Out-Null
  $s = WaitFor 30 { [E2E]::Jiggle() | Out-Null; $x = Snap; if ($x.prompt) { $x } } 'the away prompt'
  Assert ($s.prompt.ms -ge 5 * 60000) "prompt for $($s.prompt.ms) ms"
  $o = WaitFor 15 { $global:Seen = OverlayLabels; Overlay 'Yes, I was studying' } 'the away window'
  # The two answers, plus the caption's own Close (x) button since round 3. When the subject studied
  # right before is known (prompt.subject), the window names it and adds "Another subject…" (round 5).
  $ans = @($o.Labels -split ' / ' | Where-Object { $_ -ne 'Close' } | Sort-Object)
  $wantAns = 'No, I was on a break / Yes, I was studying'
  if ($s.prompt.subject) { $wantAns = 'Another subject… / No, I was on a break / Yes, I was studying' }
  Assert (($ans -join ' / ') -eq $wantAns) "buttons [$($o.Labels)] (prompt subject '$($s.prompt.subject)')"
  $b = Snap
  PressButton 'Yes, I was studying' '^Yes' | Out-Null
  $sub = $s.prompt.subject
  if (-not $sub) {
    # No obvious subject: "Yes" opens the subject step ("What did you study?"), one pill per subject.
    $p = WaitFor 15 { $global:Seen = OverlayLabels; Overlay '(^| / )Back( / |$)' } 'the subject step'
    Assert ($p.Labels -match '(^| / )General( / |$)') "subject step [$($p.Labels)]"
    $sub = 'General'
    PressButton '(^| / )Back( / |$)' '^General$' | Out-Null
  }
  $c = WaitFor 15 { $x = Snap; if (-not $x.prompt) { $x } } 'the prompt to be answered'
  WaitFor 10 { -not (Overlay 'Yes, I was studying') -and -not (Overlay '(^| / )Back( / |$)') } 'the away windows to close' | Out-Null
  Assert (@($c.subjects | Where-Object { $_.label -eq $sub }).Count -eq 1) "no study under '$sub': $(J $c.subjects)"
  $gain = (Ms $c 'study') - (Ms $b 'study')
  Assert ($gain -ge $s.prompt.ms - 5000) "study grew by $gain ms, prompt was $($s.prompt.ms) ms"
  Assert ((Ms $c 'away') -le (Ms $b 'away') - $s.prompt.ms + 5000) "away $((Ms $b 'away')) -> $((Ms $c 'away'))"
  Assert ([math]::Abs([long]$c.offUsedMs - [long]$b.offUsedMs) -lt 5000) "off-task changed $($b.offUsedMs) -> $($c.offUsedMs)"
  "away $([int]($s.prompt.ms/1000)) s; Yes moved it to study under $sub (+$([int]($gain/1000)) s); off-task unchanged"
}

Test 'R09' 'While another account holds Study Guard it pauses here and says so; it takes over when that ends' {
  $before = Snap
  Stop-Service StudyGuardWatch -Force
  Quit-Agents
  $go = Join-Path $env:RUNNER_TEMP 'hold-mutex.txt'
  Set-Content $go 'hold'
  $hs = @"
`$m = New-Object System.Threading.Mutex(`$false, 'Global\StudyGuardData')
if (-not `$m.WaitOne(5000)) { exit 3 }
Set-Content '$go.held' 'yes'
while (Test-Path '$go') { Start-Sleep -Milliseconds 300 }
`$m.ReleaseMutex()
"@
  Set-Content "$env:RUNNER_TEMP\hold-mutex.ps1" $hs
  $h = Start-Process pwsh -ArgumentList '-NoProfile', '-File', "$env:RUNNER_TEMP\hold-mutex.ps1" -PassThru -WindowStyle Hidden
  WaitFor 20 { Test-Path "$go.held" } 'the other holder to take the data lock' | Out-Null
  $p = Start-Process "$SG\StudyGuard.exe" -PassThru
  $global:Base = WaitFor 40 { FindBase } 'the local page'
  $r = WaitFor 20 { $x = ApiGet '/api/snap'; if ($x.Status -eq 503) { $x } } '/api/snap to answer 503'
  Assert ($r.Body.error -eq 'Another account on this laptop is using Study Guard right now. Switch back to it, or wait a few seconds.') "503 text '$($r.Body.error)'"
  $i = Api '/api/info'
  Assert ("$($i.day)" -eq '' -and $i.offSec -eq -1) "info day '$($i.day)' offSec $($i.offSec)"
  $m = Open-TrayMenu
  $status = $m.Items[0].Text
  Close-TrayMenu
  Assert ($status -eq 'Paused: another Windows account is using it') "tray status '$status'"
  Remove-Item $go
  $s = WaitFor 60 { $x = ApiGet '/api/snap'; $global:Seen = $x.Status; if ($x.Status -eq 200) { $x.Body } } 'Study Guard to take over'
  Assert ($s.day -eq $before.day) "day $($s.day) vs $($before.day)"
  Assert ((Ms $s 'study') -ge (Ms $before 'study') -and $s.offUsedMs -ge $before.offUsedMs) 'the counts went back'
  Start-Service StudyGuardWatch
  "503 '$($r.Body.error)'; tray '$status'; took over with day $($s.day) and counts kept"
}

Save-Logs
Finish
