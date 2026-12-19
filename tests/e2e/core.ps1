# End-to-end: the everyday features with the real release build, real windows and real Chrome tabs.
# Run from the repository root on a Windows runner: pwsh tests/e2e/core.ps1 -Setup <path to StudyGuard-Setup-x.y.z.exe>
# Order matters: the watch-only first day, then blocking starts early, then the limit, passes, marks,
# offline study, the tray and last a focus block (which can't be stopped).
param([Parameter(Mandatory = $true)][string]$Setup)
. "$PSScriptRoot\lib.ps1" -Job core

# A local time far from the 4 AM day start, so the day can't change during the run.
$z = Pick-Zone 9 15
if ($z) { Set-Zone $z } else { Say 'no zone with 09:00-15:00 local time; keeping the runner zone' }
Start-Jiggler
Build-FakeApps
Get-CfT | Out-Null
Start-Sites
Install $Setup
Close-AppWindows # the Setup screen opened at first run
Start-Chrome 'https://ncert.nic.in/textbook/class12-maths'
$global:tabs = @{}
function T1([string]$name, [string]$url) {
  if ($global:tabs[$name]) { Focus-Tab $global:tabs[$name]; if ($url) { Go $global:tabs[$name] $url }; return $global:tabs[$name] }
  $global:tabs[$name] = Tab $url
  return $global:tabs[$name]
}
$WIKI = 'https://en.wikipedia.org/wiki/Reserve_Bank_of_India'
$YT = 'https://www.youtube.com/watch?v=highlights'
$NCERT = 'https://ncert.nic.in/textbook/class12-maths'

# ---------------- watch-only first day ----------------
Test 'C01' 'The extension in Chrome connects to the installed program' {
  $s = WaitFor 60 { $x = Snap; $global:Seen = "extConnected=$($x.extConnected)"; if ($x.extConnected) { $x } } 'the extension to connect'
  # The first run opens Setup by itself. Since round 3 the program checks that the page loaded and, if its
  # own window stays blank, opens it in a normal tab instead, which can take a few seconds on a fresh Chrome:
  # wait for it here, so it doesn't take the front from the programs the next tests open.
  $w = WaitFor 30 { $x = SGAppWindow; $global:Seen = "$($x.Title)"; if ($x -and $x.Title -match 'Study Guard') { $x } } 'the first-run Setup page'
  Start-Sleep -Seconds 2
  "extConnected, everSeen=$($s.extEverSeen), watch-only=$($s.watchOnly); Setup showed as '$($w.Title)'"
}

$global:np = $null; $global:vlc = $null
Test 'C02' 'Programs: Notepad counts as essential, an unknown program (vlc.exe) as off-task' {
  $global:np = Start-Notepad
  $s = Wait-Current 'essential' 'notepad'
  $g = Gain 5
  Assert ($g.essential -ge 3000) "essential did not grow with Notepad in front ($(GainText $g))"
  Assert ($g.offUsed -le 1000) "off-task time grew with Notepad in front ($(GainText $g))"
  $d1 = Cur $s
  $global:vlc = Start-App 'vlc' 'Movie night - VLC media player'
  $s = Wait-Current 'offtask' 'vlc'
  Assert ($s.current.now.why -match 'not on your study list') "why: '$($s.current.now.why)'"
  $g = Gain 5
  Assert ($g.offtask -ge 3000 -and $g.offUsed -ge 3000) "off-task did not grow with vlc in front ($(GainText $g))"
  "$d1; $(Cur $s); $(GainText $g)"
}

Test 'C03' 'Sites in Chrome: study list, essential, the off-task list and unknown sites' {
  $out = @()
  $cases = @(
    @('https://claude.ai/artifact/profit-loss-40', 'study', 'claude.ai', 'matches claude.ai/artifact'),
    @($NCERT, 'study', 'ncert.nic.in', 'matches \*\.ncert'),
    @('https://www.google.com/search?q=compound+interest+formula', 'essential', 'google.com', 'Essential'),
    @($YT, 'offtask', 'youtube.com', 'on your list as off-task'),
    @('https://claude.ai/chat/weekend-plans', 'offtask', 'claude.ai', 'on your list as off-task'),
    @($WIKI, 'offtask', 'wikipedia.org', 'not on your study list'))
  $id = T1 'main' $cases[0][0]
  foreach ($c in $cases) {
    Go $id $c[0]
    $s = Wait-Current $c[1] ([regex]::Escape($c[2]))
    Assert ("$($s.current.now.why)" -match $c[3]) "$($c[0]): why '$($s.current.now.why)', want /$($c[3])/"
    $g = Gain 3
    Assert ($g[$c[1]] -ge 1500) "$($c[0]): $($c[1]) did not grow ($(GainText $g))"
    $out += "$($c[2])=$($c[1])"
  }
  $out -join ', '
}

Test 'C04' 'Watch-only day: the off-task pill says "practice day" and nothing is blocked' {
  $id = T1 'main' $WIKI
  Wait-Current 'offtask' 'wikipedia' | Out-Null
  $p = Wait-Pill $id { param($p) $p.full -match 'Practice day' } 'the practice-day pill'
  Assert ($p.level -eq 'neutral') "pill level $($p.level) ($($p.cls))"
  Assert (-not ((TabUrl $id) -like "$BlockPage*")) 'the tab was blocked on the watch-only day'
  $s = Snap
  Assert ($s.watchOnly -and -not $s.blocking) "watchOnly=$($s.watchOnly) blocking=$($s.blocking)"
  Assert ($p.full -match "^$($s.offLeftMin) min of off-task time left today") "pill '$($p.full)' vs offLeftMin $($s.offLeftMin)"
  "pill '$($p.full)' $($p.level); study buttons: study=$($p.study) not=$($p.not)"
}

Test 'C05' '"This is study" is offered on an unknown site and not on a site the off-task list covers' {
  $id = T1 'main' $WIKI
  $p = Wait-Pill $id { param($p) $p.full -match 'left|Over' } 'the pill on Wikipedia'
  Assert ($p.study -and $p.not) "Wikipedia: Study=$($p.study) Not study=$($p.not)"
  Go $id $YT
  Wait-Current 'offtask' 'youtube' | Out-Null
  $q = Wait-Pill $id { param($p) $p.url -match 'youtube' -and $p.full -match 'left|Over' } 'the pill on YouTube'
  Start-Sleep -Seconds 2
  $q = Pill $id
  Assert (-not $q.study) "YouTube offers 'This is study' ($(J $q))"
  $b = ApiGet '/api/block?site=www.youtube.com'
  Assert ($b.Body.canMarkStudy -eq $false) "/api/block?site=youtube canMarkStudy=$($b.Body.canMarkStudy)"
  $s = Snap
  Assert (@($s.noStudyMark) -contains 'youtube.com') "noStudyMark: $(@($s.noStudyMark) -join ',')"
  "wikipedia: Study+Not study shown; youtube: Study hidden, Not study=$($q.not); noStudyMark has youtube.com"
}

Test 'C06' 'Watch-only day: "This is study" from the pill counts as study at once' {
  $id = T1 'main' 'https://www.khanacademy.org/math/probability'
  Wait-Current 'offtask' 'khanacademy' | Out-Null
  Wait-Pill $id { param($p) $p.study } 'the Study button on Khan Academy' | Out-Null
  $r = Cdp click $id 'pill:Study'
  $p = Wait-Pill $id { param($p) $p.note -match 'study' } 'the mark message in the pill' 15
  Assert ($p.note -match 'khanacademy\.org now counts as study') "message '$($p.note)'"
  $s = Wait-Current 'study' 'khanacademy'
  $rule = RuleOf $s.settings 'site' 'khanacademy.org/*'
  Assert ($rule -and $rule.cat -eq 'study' -and $rule.enabled) "rule: $(J $rule)"
  "pill said '$($p.note)'; now $(Cur $s)"
}

Test 'C07' '/api/review lists what was used today with its bucket' {
  $rows = ApiList '/api/review'
  $names = ($rows | ForEach-Object { "$($_.name)=$($_.bucket)" }) -join ', '
  Assert ($rows | Where-Object { $_.name -match 'youtube' -and $_.bucket -eq 'offtask' -and $_.canMarkStudy -eq $false }) "no youtube row ($names)"
  Assert ($rows | Where-Object { $_.name -match 'vlc' -and $_.bucket -eq 'offtask' }) "no vlc row ($names)"
  $names
}

Test 'C08' 'Watch-only day: every settings change applies at once (looser too)' {
  $st = EditSettings { param($s) $s.passMin = 1; $s.passWaitSec = 10; $s.passesPerDay = 2; $s.limitMin = 45; AddRule $s 'app' 'studyapp.exe' 'study' }
  Assert (-not $st.pending) "pending: $(J $st.pending)"
  $a = $st.active
  Assert ($a.limitMin -eq 45 -and $a.passWaitSec -eq 10 -and $a.passMin -eq 1) "active limit $($a.limitMin) wait $($a.passWaitSec) passMin $($a.passMin)"
  $r = RuleOf $a 'app' 'studyapp.exe'
  Assert ($r -and $r.enabled -and $r.cat -eq 'study') "studyapp rule: $(J $r)"
  $app = Start-App 'studyapp' 'Quant practice - Study app'
  $s = Wait-Current 'study' 'studyapp'
  $g = Gain 4
  Assert ($g.study -ge 2500) "study did not grow with studyapp in front ($(GainText $g))"
  $app.Proc | Stop-Process -Force
  "limit 30->45 (looser) applied at once; studyapp.exe study rule active; $(Cur $s)"
}

# ---------------- normal days: blocking starts early ----------------
Test 'C09' '"Start blocking now" ends the watch-only day' {
  PostOK '/api/enforce-now' $null | Out-Null
  $s = WaitFor 10 { $x = Snap; if (-not $x.watchOnly) { $x } } 'watch-only to end'
  "watchOnly=$($s.watchOnly), events: $(@($s.events)[-1])"
}

Test 'C10' 'Settings: a stricter limit applies now' {
  $s = Snap
  $want = [int]$s.offUsedMin + 11
  Assert ($want -lt $s.limitMin) "off-task used $($s.offUsedMin) min already; can't make a stricter limit of +11"
  $st = EditSettings { param($x) $x.limitMin = $want }
  Assert ($st.active.limitMin -eq $want) "active limit $($st.active.limitMin), want $want"
  Assert (-not $st.pending -or $st.pending.limitMin -eq $want) "pending limit $($st.pending.limitMin)"
  $s = Snap
  Assert ($s.limitMin -eq $want) "snap limitMin $($s.limitMin)"
  "limit $($s.settings.limitMin) -> $want now (used $($s.offUsedMin), left $($s.offLeftMin))"
}

Test 'C11' 'Settings: looser changes wait for tomorrow, and can be cancelled' {
  $s = Snap
  $lim = $s.limitMin
  $st = EditSettings { param($x) $x.limitMin = 120; $x.passesPerDay = 4; AddRule $x 'site' 'example.org/*' 'study' }
  Assert ($st.active.limitMin -eq $lim) "active limit changed to $($st.active.limitMin)"
  Assert ($st.active.passesPerDay -eq 2) "active passes changed to $($st.active.passesPerDay)"
  Assert ($st.pending -and $st.pending.limitMin -eq 120 -and $st.pending.passesPerDay -eq 4) "pending: $(J $st.pending)"
  $ra = RuleOf $st.active 'site' 'example.org/*'
  Assert (-not $ra -or -not $ra.enabled) "the new study rule is on today: $(J $ra)"
  $rp = RuleOf $st.pending 'site' 'example.org/*'
  Assert ($rp -and $rp.enabled) "the new study rule is not on for tomorrow: $(J $rp)"
  $tomorrow = ([datetime]::ParseExact($s.day, 'yyyy-MM-dd', $null)).AddDays(1).ToString('yyyy-MM-dd')
  Assert ($st.pendingFromDay -eq $tomorrow) "pendingFromDay $($st.pendingFromDay), want $tomorrow"
  PostOK '/api/settings/cancel' $null | Out-Null
  $s2 = Snap
  Assert (-not $s2.pending) "pending after cancel: $(J $s2.pending)"
  Assert ($s2.limitMin -eq $lim) "limit after cancel $($s2.limitMin)"
  "limit $lim->120 and passes 2->4 pending from $($st.pendingFromDay), new study rule off today; cancel cleared it"
}

Test 'C12' 'Near the limit the pill turns amber (10 min or less left)' {
  $id = T1 'main' $WIKI
  Wait-Current 'offtask' 'wikipedia' | Out-Null
  $p = Wait-Pill $id { param($p) $p.full -match '^\d+ min of off-task time left today\.$' } 'the pill with minutes left'
  $first = "'$($p.full)' $($p.level)"
  if ($p.full -match '^(\d+) min of') { if ([int]$Matches[1] -gt 10) { Assert ($p.level -eq 'neutral') "pill '$($p.full)' is $($p.level), want neutral above 10 min" } }
  $p = Wait-Pill $id { param($p) $p.full -match '^(10|[1-9]) min of off-task time left today\.$' } 'the pill to reach 10 min left' 100
  Assert ($p.level -eq 'amber') "pill '$($p.full)' is $($p.level), want amber"
  $s = Snap
  Assert ($p.full -match "^$($s.offLeftMin) min of") "pill '$($p.full)' vs offLeftMin $($s.offLeftMin)"
  "$first -> '$($p.full)' $($p.level)"
}

Test 'C13' 'The numbers agree: snapshot, week, the extension, the popup and the pill (floored minutes)' {
  $id = T1 'main' $WIKI
  $why = ''
  for ($i = 0; $i -lt 6; $i++) {
    $s = Snap
    $wk = Week 7
    $w = $wk | Where-Object { $_.day -eq $s.day } | Select-Object -First 1
    $e = ExtNumbers
    $s2 = Snap
    if ($s2.offUsedMin -ne $s.offUsedMin -or $s2.studyMin -ne $s.studyMin) { $why = 'minute changed mid-read'; Start-Sleep 3; continue }
    $why = @()
    if ($s.studyMin -ne (FloorMin (Ms $s 'study'))) { $why += "snap studyMin $($s.studyMin) vs floor(ms.study)=$(FloorMin (Ms $s 'study'))" }
    if ($s.offUsedMin -ne (FloorMin $s.offUsedMs)) { $why += "snap offUsedMin $($s.offUsedMin) vs floor(offUsedMs)=$(FloorMin $s.offUsedMs)" }
    if ($s.offLeftMin -ne [math]::Max(0, $s.limitMin - $s.offUsedMin)) { $why += "offLeftMin $($s.offLeftMin) vs limit-used" }
    if (-not $w) { $why += "no week row for $($s.day) (rows: $(($wk | ForEach-Object { $_.day }) -join ','))" } else {
      if ($w.studyMin -ne $s.studyMin) { $why += "week studyMin $($w.studyMin) vs $($s.studyMin)" }
      if ($w.offUsedMin -ne $s.offUsedMin) { $why += "week offUsedMin $($w.offUsedMin) vs $($s.offUsedMin)" }
    }
    if ($e.studyMin -ne $s.studyMin -or $e.offUsedMin -ne $s.offUsedMin -or $e.offLeftMin -ne $s.offLeftMin -or $e.limitMin -ne $s.limitMin) {
      $why += "extension study/used/left/limit $($e.studyMin)/$($e.offUsedMin)/$($e.offLeftMin)/$($e.limitMin) vs $($s.studyMin)/$($s.offUsedMin)/$($s.offLeftMin)/$($s.limitMin)"
    }
    $p = Pill $id
    if ($p.full -notmatch "^$($s.offLeftMin) min of off-task time left") { $why += "pill '$($p.full)' vs $($s.offLeftMin) min left" }
    if (-not $why.Count) { break }
    $why = $why -join '; '
    Start-Sleep 3
  }
  if ($why) { Bug "numbers disagree: $why" }
  # The popup page reads the same answer.
  $pop = Tab "chrome-extension://$ExtId/popup.html"
  $pv = WaitFor 10 { $v = Js $pop "JSON.stringify({state: document.getElementById('state').textContent, study: document.getElementById('study').textContent, left: document.getElementById('left').textContent, used: document.getElementById('used').textContent})" | ConvertFrom-Json; if ($v.state -eq 'Connected') { $v } } 'the popup to connect'
  $s = Snap
  Close-Tab $pop
  Assert ($pv.left -eq "$($s.offLeftMin) min" -or $pv.left -eq "$($s.offLeftMin + 1) min") "popup left '$($pv.left)' vs $($s.offLeftMin)"
  Assert ($pv.used -match "^$($s.offUsedMin)|^$($s.offUsedMin - 1) of $($s.limitMin) min used") "popup used '$($pv.used)' vs $($s.offUsedMin) of $($s.limitMin)"
  "study $($s.studyMin) min, off-task $($s.offUsedMin) of $($s.limitMin), left $($s.offLeftMin): snap = week = extension = pill; popup '$($pv.study)' / '$($pv.left)' / '$($pv.used)'"
}

# ---------------- the limit and the block ----------------
$global:blocked = $false
Test 'C14' 'At the limit the off-task tab goes to the block page, which says why and until when' {
  $s = Snap
  $want = [int]$s.offUsedMin + 1
  $st = EditSettings { param($x) $x.limitMin = $want }
  Assert ($st.active.limitMin -eq $want) "stricter limit not applied: $($st.active.limitMin)"
  $id = T1 'main' $WIKI
  $u = WaitFor 120 { $x = TabUrl $id; $global:Seen = $x; if ($x -like "$BlockPage*") { $x } } 'the Wikipedia tab to be blocked' 1000
  $global:blocked = $true
  $s = Snap
  Assert ($s.blocking -and $s.blockReason -eq 'limit') "blocking=$($s.blocking) reason=$($s.blockReason)"
  $b = WaitFor 10 { $x = BlockPageInfo $id; if ($x.cls -eq 'limit') { $x } } 'the block page to load'
  Assert ($b.reason -eq 'Off-task time is used up for today') "heading '$($b.reason)'"
  $nb = [string][char]0x00A0 # B17: a clock time is joined to its AM/PM by a no-break space
  Assert ($b.what -eq "en.wikipedia.org is off-task and blocked until 4${nb}AM. " -and $b.ends -eq 'Study sites still open.') "body '$($b.what)$($b.ends)'"
  Assert ($b.untilk -eq 'Back at' -and $b.until -eq "4${nb}AM") "until '$($b.untilk) $($b.until)'"
  Assert ($b.passShown -and $b.pass -match '^2 passes left \(1 min each\)\. Get one in Study Guard, then try this page again\.$') "pass line '$($b.pass)'"
  Assert ($b.back -match '^Back to ') "primary button '$($b.back)'"
  Assert ($b.host -eq 'en.wikipedia.org') "site shown '$($b.host)'"
  "blocked at used $($s.offUsedMin) of $($s.limitMin): '$($b.reason)' / '$($b.what)$($b.ends)' / '$($b.untilk) $($b.until)' / '$($b.pass)'"
}

Test 'C15' 'The block page offers "This is study" for a site no off-task rule covers (Wikipedia)' {
  Assert $blocked 'not blocked'
  $id = $tabs['main']
  $b = BlockPageInfo $id
  $api = ApiGet '/api/block?site=en.wikipedia.org'
  $plain = ApiGet '/api/block'
  if (-not $b.mark) {
    Bug ("the block page hides 'This is study' for en.wikipedia.org although /api/block?site=en.wikipedia.org answers canMarkStudy=$($api.Body.canMarkStudy): " +
      "the extension asks GET /api/block without ?site= (background.js blockInfo), which answers canMarkStudy=$($plain.Body.canMarkStudy)")
  }
  "markbox shown"
}

Test 'C16' 'The block page hides "This is study" for a site on the off-task list (YouTube)' {
  Assert $blocked 'not blocked'
  $id = T1 'yt' $YT
  WaitFor 30 { (TabUrl $id) -like "$BlockPage*" } 'the YouTube tab to be blocked' 1000 | Out-Null
  $b = WaitFor 10 { $x = BlockPageInfo $id; if ($x.cls -eq 'limit') { $x } } 'the block page to load'
  Assert (-not $b.mark) 'YouTube block page offers This is study'
  "youtube blocked; markbox hidden"
}

Test 'C17' 'While blocked, study and essential sites and programs still work' {
  Assert $blocked 'not blocked'
  $id = T1 'study' $NCERT
  $s = Wait-Current 'study' 'ncert'
  Start-Sleep 3
  Assert (-not ((TabUrl $id) -like "$BlockPage*")) 'NCERT was blocked'
  Go $id 'https://www.google.com/search?q=rbi+repo+rate'
  Wait-Current 'essential' 'google' | Out-Null
  Start-Sleep 3
  Assert (-not ((TabUrl $id) -like "$BlockPage*")) 'Google Search was blocked'
  Show-App $np | Out-Null
  Wait-Current 'essential' 'notepad' | Out-Null
  Start-Sleep 3
  Assert (-not (Overlay 'Open Study Guard')) "a block window came up over Notepad"
  "ncert study, google search essential, notepad essential: none blocked"
}

Test 'C18' 'An off-task program at the limit is minimized and covered by the full-screen block window' {
  Assert $blocked 'not blocked'
  Show-App $vlc | Out-Null
  $seen = $null; $min = $false
  $t0 = Get-Date
  while (((Get-Date) - $t0).TotalSeconds -lt 20 -and -not ($seen -and $min)) {
    if (-not $seen) { $o = Overlay 'Open Study Guard'; if ($o) { $seen = $o } }
    if ([E2E]::Iconic($vlc.Hwnd)) { $min = $true }
    Start-Sleep -Milliseconds 200
  }
  Assert $seen "no block window (seen: $(OverlayLabels))"
  Assert $min 'vlc was not minimized'
  $r = $seen.Rect
  $full = (($r[2] - $r[0]) -ge 1000 -and ($r[3] - $r[1]) -ge 600)
  Assert $full "block window is $($r[2]-$r[0])x$($r[3]-$r[1]), not full screen"
  "block window [$($seen.Labels)] $($r[2]-$r[0])x$($r[3]-$r[1]); vlc minimized"
}
Show-App $np | Out-Null

# ---------------- passes ----------------
$global:sentence = (Snap).sentence
Test 'C19' 'A pass: the wait, early and wrong sentences refused, then the pass opens the site' {
  Assert $blocked 'not blocked'
  $r1 = PostOK '/api/pass/request' $null
  $ready = T $r1.readyAt
  $wait = ($ready - [DateTime]::UtcNow).TotalSeconds
  Assert ($wait -gt 5 -and $wait -le 11) "wait $wait s, want about 10"
  $e = Post '/api/pass/confirm' @{ sentence = $sentence }
  Assert ($e.Status -ne 200 -and $e.Body.error -eq "The wait isn't over yet.") "early confirm: $($e.Status) $($e.Body.error)"
  Start-Sleep 2
  $r2 = PostOK '/api/pass/request' $null
  Assert ((T $r2.readyAt) -eq $ready) "asking again moved the wait: $($r1.readyAt) -> $($r2.readyAt)"
  while ([DateTime]::UtcNow -lt $ready.AddSeconds(1)) { Start-Sleep -Milliseconds 300 }
  $e = Post '/api/pass/confirm' @{ sentence = 'I am choosing study' }
  Assert ($e.Status -ne 200 -and $e.Body.error -eq "The sentence doesn't match. Type it exactly as shown.") "wrong sentence: $($e.Status) $($e.Body.error)"
  $ok = PostOK '/api/pass/confirm' @{ sentence = $sentence.ToUpper() + '!' }
  $until = T $ok.until
  $len = ($until - [DateTime]::UtcNow).TotalSeconds
  Assert ($len -gt 50 -and $len -le 61) "pass length $len s, want 1 min"
  $s = Snap
  Assert ($s.passesUsed -eq 1 -and -not $s.blocking) "passesUsed $($s.passesUsed) blocking $($s.blocking)"
  "sentence '$sentence'; wait $([int]$wait) s; early/wrong refused; pass until $($ok.until)"
}

Test 'C20' 'During a pass the site opens, the pill shows the pass countdown in amber, and the time runs down' {
  $id = $tabs['main']
  Focus-Tab $id
  Go $id $WIKI
  Wait-Current 'offtask' 'wikipedia' | Out-Null
  $p = Wait-Pill $id { param($p) $p.full -match '^Pass: \d+:\d\d left\. Then off-task sites block again\.$' } 'the pass pill'
  Assert ($p.level -eq 'amber') "pass pill level $($p.level)"
  $a = (Snap).passLeftSec
  Start-Sleep 5
  $b = (Snap).passLeftSec
  Assert ($a -gt 0 -and $b -lt $a -and $b -ge $a - 7) "passLeftSec $a -> $b"
  Assert (-not ((TabUrl $id) -like "$BlockPage*")) 'blocked during the pass'
  "pill '$($p.full)' amber; passLeftSec $a -> $b"
}

Test 'C21' 'When the pass ends, off-task sites block again' {
  $id = T1 'insta' 'https://www.instagram.com/reels'
  $u = WaitFor 80 { $x = TabUrl $id; $global:Seen = "$x passLeft=$((Snap).passLeftSec)"; if ($x -like "$BlockPage*") { $x } } 'the block after the pass' 1000
  $s = Snap
  Assert ($s.blocking -and $s.passLeftSec -eq 0) "blocking $($s.blocking) passLeftSec $($s.passLeftSec)"
  "instagram blocked again after the pass"
}

Test 'C22' 'Passes per day: the second pass works, a third is refused' {
  $r = PostOK '/api/pass/request' $null
  $ready = T $r.readyAt
  while ([DateTime]::UtcNow -lt $ready.AddSeconds(1)) { Start-Sleep -Milliseconds 300 }
  $ok = PostOK '/api/pass/confirm' @{ sentence = $sentence }
  $e = Post '/api/pass/request' $null
  Assert ($e.Status -ne 200 -and $e.Body.error -eq 'No passes left today.') "third pass: $($e.Status) $(J $e.Body)"
  $s = Snap
  Assert ($s.passesUsed -eq 2) "passesUsed $($s.passesUsed)"
  "pass 2 until $($ok.until); third refused: '$($e.Body.error)'"
}

# ---------------- marks ----------------
Test 'C23' '"This is study" from the pill: not counted today, study from tomorrow' {
  $id = $tabs['main']
  Focus-Tab $id
  Go $id $WIKI
  Wait-Current 'offtask' 'wikipedia' | Out-Null
  Wait-Pill $id { param($p) $p.study } 'the Study button during the pass' | Out-Null
  Cdp click $id 'pill:Study' | Out-Null
  $p = Wait-Pill $id { param($p) $p.note -match 'tomorrow|study' } 'the mark message' 15
  Assert ($p.note -match "^((en\.)?wikipedia\.org) won't count against you for the rest of today, and counts as study from tomorrow \(4\s?AM\)\. 2 marks left today\.$") "message '$($p.note)'"
  $name = $Matches[1]
  $s = Wait-Current 'essential' 'wikipedia'
  Assert (@($s.marked) -contains $name -and $s.marksLeft -eq 2) "marked $(@($s.marked) -join ',') left $($s.marksLeft)"
  $ra = RuleOf $s.settings 'site' "$name/*"
  Assert ($ra -and $ra.cat -eq 'essential') "today's rule: $(J $ra)"
  $rp = RuleOf $s.pending 'site' "$name/*"
  Assert ($rp -and $rp.cat -eq 'study' -and $rp.enabled) "tomorrow's rule: $(J $rp)"
  "'$($p.note)'; now $(Cur $s)"
}

Test 'C24' 'Marks: three a day, never for the off-task list or what is already study; "Not study" applies at once' {
  $m1 = PostOK '/api/mark' @{ host = 'stackoverflow.com'; study = $true }
  $m2 = PostOK '/api/mark' @{ host = 'https://www.example.net/page'; study = $true }
  Assert ($m2.message -match 'No marks left today\.$') "third mark message '$($m2.message)'"
  $e = Post '/api/mark' @{ host = 'www.instagram.com'; study = $true }
  Assert ($e.Status -ne 200 -and $e.Body.error -match '^You can mark 3 sites a day as study') "fourth mark: $($e.Status) $(J $e.Body)"
  $e = Post '/api/mark' @{ host = 'www.youtube.com'; study = $true }
  Assert ($e.Status -ne 200 -and $e.Body.error -match '^youtube\.com is on your off-task list') "youtube mark: $(J $e.Body)"
  $e = Post '/api/mark' @{ host = 'ncert.nic.in'; study = $true }
  Assert ($e.Status -ne 200 -and $e.Body.error -eq 'ncert.nic.in already counts as study.') "ncert mark: $(J $e.Body)"
  $n = PostOK '/api/mark' @{ host = 'www.example.com'; study = $false }
  Assert ($n.message -eq 'example.com now counts as off-task.') "not-study message '$($n.message)'"
  $s = Snap
  $r = RuleOf $s.settings 'site' '*.example.com/*'
  Assert ($r -and $r.cat -eq 'offtask' -and $r.enabled) "Not study rule today: $(J $r)"
  Assert ($s.marksLeft -eq 0) "marksLeft $($s.marksLeft)"
  "marks 2 and 3 ok, 4th refused; youtube and ncert refused; example.com off-task now"
}

# ---------------- the tray and Study Guard's own window ----------------
Test 'C25' 'Tray menu: status line and items; "Open Study Guard" opens its window, which counts as essential' {
  $m = Open-TrayMenu
  $texts = @($m.Items | ForEach-Object Text)
  # Items named like the app's tabs; "Open Study Guard" is the bold default item (MF_DEFAULT 0x1000).
  $want = 'Open Study Guard', 'Start a focus block…', 'Offline study…', 'Today', 'Week', 'Record', 'Rules', 'Setup', 'Help'
  foreach ($w in $want) { Assert ($texts -contains $w) "menu lacks '$w' (items: $($texts -join ' | '))" }
  foreach ($old in 'Check the record', 'Settings', 'Setup and help') { Assert (-not ($texts -contains $old)) "old menu item '$old' still there" }
  $open = $m.Items | Where-Object { $_.Text -eq 'Open Study Guard' } | Select-Object -First 1
  Assert (($open.State -band 0x1000) -ne 0) "'Open Study Guard' is not the bold default item (state $($open.State))"
  $s = Snap
  $status = $m.Items[0]
  Close-TrayMenu
  Assert ($status.Grayed -and $status.Text -match "(^|· )Studied .+ · Off-task $($s.offUsedMin) of $($s.limitMin) min used$") "status line '$($status.Text)' grayed=$($status.Grayed)"
  Close-AppWindows
  $m = Open-TrayMenu
  Click-MenuItem $m 'Open Study Guard' | Out-Null
  $w = WaitFor 30 { SGAppWindow } 'Study Guard''s window in Chrome'
  $cmd = AppWindows | Where-Object { $_ -match '--app=http://127\.0\.0\.1:4761\d/' } | Select-Object -First 1
  Assert $cmd 'no Chrome --app window for Study Guard'
  Front $w.Hwnd | Out-Null
  $s = Wait-Current 'essential' '^Study Guard$'
  "menu: $($texts -join ' | '); window '$($w.Title)' counts as $(Cur $s)"
}

Test 'C26' 'Tray menu: "Record" opens the check page' {
  Close-AppWindows
  Start-Sleep 4 # openApp ignores a second open within 3 s
  $m = Open-TrayMenu
  Click-MenuItem $m 'Record' | Out-Null
  $c = WaitFor 30 { AppWindows | Where-Object { $_ -match '#check' } | Select-Object -First 1 } 'a window with #check'
  $w = WaitFor 30 { SGAppWindow } 'the check window'
  Front $w.Hwnd | Out-Null
  $s = Wait-Current 'essential' '^Study Guard$'
  "$($c.Substring($c.IndexOf('--app'))) titled '$($w.Title)', counts as $(Cur $s)"
}

# ---------------- offline study ----------------
$global:offline = $false
Test 'C27' 'Offline study: the timer window comes up and the time counts as study' {
  PostOK '/api/offline/start' @{ subject = 'Maths' } | Out-Null
  $global:offline = $true
  $o = WaitFor 15 { $global:Seen = OverlayLabels; Overlay '\bPause\b' } 'the offline timer window'
  # With no check due, the running timer offers only Pause and Stop (round 3).
  Assert ($o.Labels -match '\bPause\b' -and $o.Labels -match '\bStop\b' -and $o.Labels -notmatch 'still studying') "buttons [$($o.Labels)]"
  $w = SGAppWindow
  Assert $w 'Study Guard''s window is gone'
  Front $w.Hwnd | Out-Null
  $s = Wait-Current 'study' '^Offline study$'
  Assert ($s.offline.active -and $s.offline.subject -eq 'Maths') "offline $(J $s.offline)"
  $e = Post '/api/offline/start' @{ subject = 'Quant' }
  Assert ($e.Body.error -eq 'Offline study is already running.') "second start: $(J $e.Body)"
  "window [$($o.Labels)]; $(Cur $s)"
}

Test 'C28' 'Offline study does not pause while Study Guard''s own window is in front and in use' {
  Assert $offline 'offline not running'
  $w = SGAppWindow
  Front $w.Hwnd | Out-Null
  $a = Snap
  $t0 = Get-Date
  while (((Get-Date) - $t0).TotalSeconds -lt 20) { [E2E]::Jiggle() | Out-Null; if (-not [E2E]::Front($w.Hwnd)) { Say "front: $(FgText)" }; Start-Sleep 2 }
  $b = Snap
  Assert (-not $b.offline.paused) "paused with Study Guard in front ($(Cur $b))"
  Assert ($b.offlineElapsedSec -ge $a.offlineElapsedSec + 15) "elapsed $($a.offlineElapsedSec) -> $($b.offlineElapsedSec)"
  Assert ((Ms $b 'study') - (Ms $a 'study') -ge 15000) "study $((Ms $a 'study')) -> $((Ms $b 'study'))"
  "elapsed $($a.offlineElapsedSec) -> $($b.offlineElapsedSec) s with '$($w.Title)' in front; $(Cur $b)"
}

Test 'C29' 'Offline study pauses when another program is used; Resume, Pause and Stop on its window work' {
  Assert $offline 'offline not running'
  Show-App $np | Out-Null
  $s = WaitFor 30 { [E2E]::Jiggle() | Out-Null; $x = Snap; $global:Seen = "$(Cur $x) paused=$($x.offline.paused)"; if ($x.offline.paused) { $x } } 'offline study to pause with Notepad in use'
  # While another program is in use the timer window stays hidden (that time is sorted as usual);
  # it comes back, paused, once Study Guard's own window is in front.
  Front (SGAppWindow).Hwnd | Out-Null
  $o = WaitFor 15 { [E2E]::Jiggle() | Out-Null; $global:Seen = OverlayLabels; Overlay '\bResume\b' } 'the paused window with Study Guard in front'
  Assert ($o.Labels -match '\bResume\b' -and $o.Labels -match '\bStop\b') "paused buttons [$($o.Labels)]"
  PressButton '\bResume\b' '^Resume$' | Out-Null
  WaitFor 10 { -not (Snap).offline.paused } 'Resume to take effect' | Out-Null
  PressButton '\bPause\b' '^Pause$' | Out-Null
  WaitFor 10 { (Snap).offline.paused } 'Pause to take effect' | Out-Null
  PressButton '\bResume\b' '^Stop$' | Out-Null
  $e = WaitFor 10 { $x = Snap; if (-not $x.offline) { $x } } 'Stop to end offline study'
  WaitFor 10 { -not (Overlay 'Resume|\bPause\b|still studying') } 'the timer window to close' | Out-Null
  $global:offline = $false
  "paused: '$(Cur $s)'; Resume, Pause, Stop pressed; window closed"
}
if ($offline) { try { Post '/api/offline/stop' $null | Out-Null } catch {} }

# ---------------- focus block (last: it can't be stopped) ----------------
Test 'C30' 'A focus block blocks off-task sites with its own page; passes are refused' {
  $r = PostOK '/api/focus' @{ min = 10 }
  $len = ((T $r.until) - [DateTime]::UtcNow).TotalMinutes
  Assert ($len -gt 9.5 -and $len -le 10.1) "focus length $len min"
  $s = Snap
  Assert ($s.blocking -and $s.blockReason -eq 'focus') "blocking $($s.blocking) reason $($s.blockReason)"
  $e = Post '/api/focus' @{ min = 10 }
  Assert ($e.Body.error -eq 'A focus block is already running.') "second focus: $(J $e.Body)"
  $e = Post '/api/pass/request' $null
  Assert ($e.Body.error -match "^Passes don't work during a focus block|^No passes left today") "pass in focus: $(J $e.Body)"
  $id = T1 'yt' $YT
  Go $id $YT
  WaitFor 30 { (TabUrl $id) -like "$BlockPage*" } 'the YouTube tab to be blocked' 1000 | Out-Null
  $b = WaitFor 15 { $x = BlockPageInfo $id; if ($x.cls -eq 'focus') { $x } } 'the focus block page'
  Assert ($b.reason -eq 'A focus block is on') "heading '$($b.reason)'"
  Assert ($b.untilk -eq 'Left in this block' -and $b.until -match '^\d{1,2}:\d\d$') "until '$($b.untilk)' '$($b.until)'"
  Assert (-not $b.passShown) 'pass line shown during focus'
  "focus until $($r.until); page '$($b.reason)' / '$($b.untilk)' / '$($b.until)'; pass: '$($e.Body.error)'"
}

Test 'C31' 'During a focus block study still counts and an off-task program gets the focus block window' {
  $id = T1 'study' $NCERT
  Wait-Current 'study' 'ncert' | Out-Null
  $g = Gain 4
  Assert ($g.study -ge 2500) "study did not grow ($(GainText $g))"
  Show-App $vlc | Out-Null
  $o = WaitFor 15 { Overlay 'Open Study Guard' } 'the block window over vlc' 200
  Show-App $np | Out-Null
  "ncert study during focus; block window [$($o.Labels)] over vlc"
}

Test 'C32' '"Report a problem" saves the report with what was counted at the time, and lists it' {
  $e = Post '/api/problem' @{ text = '   ' }
  Assert ($e.Status -ne 200 -and $e.Body.error -eq 'Write what went wrong first.') "empty report: $($e.Status) $(J $e.Body)"
  $text = "e2e report $(Get-Random)"
  PostOK '/api/problem' @{ text = $text } | Out-Null
  $p = ApiList '/api/problems'
  Assert ($p.Count -ge 1 -and $p[0].text -eq $text) "newest report: $(J $p[0])"
  Assert ($p[0].now -match '^[a-z]+: ' -and $p[0].time -match '^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$') "report fields: $(J $p[0])"
  "saved and listed: $(J $p[0])"
}

Save-Logs
Stop-Chrome
Finish
