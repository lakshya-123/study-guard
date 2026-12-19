# Shared helpers for the Study Guard end-to-end tests (PowerShell 7 on a real Windows runner).
# Dot-source it: . "$PSScriptRoot\lib.ps1" -Job <name>
# Every test is Test <id> <title> { ...; return 'detail' }: it passes unless the block throws.
# Results go to $env:E2E_OUT\results-<job>.txt as "PASS <job>/<id> <title> :: <detail>" / "FAIL ...".
# A FAIL whose detail starts with "PRODUCT BUG:" is a fault in Study Guard itself, not in the test.
param([Parameter(Mandatory = $true)][string]$Job)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$global:E2EDir = $PSScriptRoot
$global:Job = $Job
$global:Out = if ($env:E2E_OUT) { $env:E2E_OUT } else { Join-Path $env:RUNNER_TEMP 'e2e-out' }
New-Item -ItemType Directory -Force $global:Out | Out-Null
$global:ResultsFile = Join-Path $global:Out "results-$Job.txt"
$global:LogFile = Join-Path $global:Out "log-$Job.txt"
Set-Content $global:ResultsFile -Value @() -Encoding utf8
$global:Fails = 0
$global:Passes = 0
$global:SG = 'C:\Program Files\Study Guard'
$global:DataDir = "$env:ProgramData\StudyGuard\data"
$global:AliveDir = "$env:ProgramData\StudyGuard\alive"
$global:ExtId = 'mpjmllbhmpechdoodebpebolclkgpbel'
$env:EXT_ID = $global:ExtId
$global:Sentence = 'I am removing Study Guard on purpose'

if (-not ('E2E' -as [type])) {
  Add-Type -TypeDefinition (Get-Content (Join-Path $PSScriptRoot 'Win32.cs') -Raw)
}

function Say([string]$m) {
  $l = "$(Get-Date -Format 'HH:mm:ss') $m"
  Write-Host $l
  Add-Content -Path $global:LogFile -Value $l -Encoding utf8
}

function Record([bool]$ok, [string]$id, [string]$title, [string]$detail) {
  $detail = ($detail -replace '\s+', ' ').Trim()
  if ($detail.Length -gt 900) { $detail = $detail.Substring(0, 900) + '...' }
  $line = "$(if ($ok) { 'PASS' } else { 'FAIL' }) $global:Job/$id $title :: $detail"
  if ($ok) { $global:Passes++ } else { $global:Fails++ }
  Add-Content -Path $global:ResultsFile -Value $line -Encoding utf8
  if ($ok) { Write-Host "  $line" -ForegroundColor Green } else { Write-Host "  $line" -ForegroundColor Red; Write-Host "::error::$line" }
  Add-Content -Path $global:LogFile -Value "  $line" -Encoding utf8
}

# Test runs one check. The block returns a short detail on success and throws (or uses Assert) to fail.
function Test([string]$id, [string]$title, [scriptblock]$body) {
  Say "-- $id $title"
  try {
    $d = & $body
    Record $true $id $title ([string]($d | Select-Object -Last 1))
  } catch {
    $msg = $_.Exception.Message
    if ($_.InvocationInfo -and $_.InvocationInfo.ScriptLineNumber) { $msg += " (line $($_.InvocationInfo.ScriptLineNumber))" }
    Record $false $id $title $msg
    try { Save-Diag $id } catch {}
  }
}

function Assert($cond, [string]$msg) { if (-not $cond) { throw $msg } }
# Bug fails a check because Study Guard itself is wrong (the message carries the evidence).
function Bug([string]$msg) { throw "PRODUCT BUG: $msg" }
function AssertP($cond, [string]$msg) { if (-not $cond) { Bug $msg } }

# Blocked records a test that couldn't run because something it needs failed before it (counts as a FAIL).
function Blocked([string]$id, [string]$title, [string]$why) { Record $false $id $title "not run: $why" }

function Finish {
  $sum = "$($global:Job): $($global:Passes) passed, $($global:Fails) failed"
  Say $sum
  Add-Content -Path $global:ResultsFile -Value "# $sum" -Encoding utf8
  if ($global:Fails -gt 0) { exit 1 }
  exit 0
}

# WaitFor polls $cond (every $every ms) until it returns something truthy, for at most $sec seconds.
# What the condition puts in $global:Seen goes into the timeout message (what was there instead).
# The names inside WaitFor start with __ because the condition block runs in WaitFor's scope
# (PowerShell scoping is dynamic): a block that uses $cond or $sec would otherwise see WaitFor's own.
function WaitFor([double]$__sec, [scriptblock]$__cond, [string]$__what, [int]$__every = 500) {
  $__deadline = (Get-Date).AddSeconds($__sec)
  $__last = $null
  $global:Seen = ''
  while ($true) {
    try { $__last = & $__cond } catch { $__last = $null; $global:Seen = "error: $($_.Exception.Message)" }
    if ($__last) { return $__last }
    if ((Get-Date) -gt $__deadline) { throw "timed out after $__sec s waiting for $__what$(if ($global:Seen) { " (seen: $global:Seen)" })" }
    Start-Sleep -Milliseconds $__every
  }
}

# ---------- the program's local API ----------
$global:Base = $null
function FindBase {
  foreach ($port in 47615, 47616, 47617) {
    try { Invoke-RestMethod "http://127.0.0.1:$port/api/info" -TimeoutSec 3 | Out-Null; return "http://127.0.0.1:$port" } catch {}
  }
  return $null
}
function Api([string]$path) { Invoke-RestMethod "$global:Base$path" -TimeoutSec 15 }
# ApiList: a JSON array as a flat list (Invoke-RestMethod hands an array back as one object).
function ApiList([string]$path) { @((Api $path) | ForEach-Object { $_ }) }
function Snap { Invoke-RestMethod "$global:Base/api/snap" -TimeoutSec 15 }
function Week([int]$n = 7) { @((Invoke-RestMethod "$global:Base/api/week?n=$n" -TimeoutSec 15) | ForEach-Object { $_ }) }
# ApiGet returns @{Status; Body} without throwing on an error status.
function ApiGet([string]$path) {
  $r = Invoke-WebRequest "$global:Base$path" -SkipHttpErrorCheck -TimeoutSec 15
  $b = $null
  try { $b = $r.Content | ConvertFrom-Json } catch { $b = [pscustomobject]@{ raw = "$($r.Content)" } }
  return [pscustomobject]@{ Status = [int]$r.StatusCode; Body = $b }
}
# Post sends what Study Guard's own page sends. Returns @{Status; Body} (the error text is in Body.error).
function Post([string]$path, $body) {
  $json = if ($null -eq $body) { '{}' } else { $body | ConvertTo-Json -Depth 30 -Compress }
  $r = Invoke-WebRequest "$global:Base$path" -Method Post -Body $json -ContentType 'application/json' `
    -Headers @{ Origin = $global:Base; 'X-SG' = '1' } -SkipHttpErrorCheck -TimeoutSec 20
  $b = $null
  try { $b = $r.Content | ConvertFrom-Json } catch { $b = [pscustomobject]@{ raw = "$($r.Content)" } }
  return [pscustomobject]@{ Status = [int]$r.StatusCode; Body = $b }
}
function PostOK([string]$path, $body) {
  $r = Post $path $body
  if ($r.Status -ne 200) { throw "POST $path answered $($r.Status): $($r.Body | ConvertTo-Json -Compress -Depth 5)" }
  return $r.Body
}
# Plain: a text with its no-break spaces (U+00A0, between a clock time and its AM/PM) as plain spaces, for
# comparing with a pattern typed with ordinary spaces.
function Plain($s) { "$s" -replace [char]0x00A0, ' ' }
function J($o) { $o | ConvertTo-Json -Compress -Depth 6 }
function Ms($snap, [string]$bucket) { $v = $snap.ms.$bucket; if ($null -eq $v) { return [long]0 }; return [long]$v }
function Cur($snap) { "$($snap.current.bucket): $($snap.current.now.label)$(if ($snap.current.now.why) { " ($($snap.current.now.why))" })" }
function FloorMin([double]$ms) { if ($ms -le 0) { return 0 }; return [int][math]::Floor($ms / 60000) }
function T($v) {
  if ($null -eq $v -or "$v" -eq '') { return $null }
  if ($v -is [datetime]) { return $v.ToUniversalTime() }
  if ($v -is [datetimeoffset]) { return $v.UtcDateTime }
  return ([datetimeoffset]::Parse([string]$v)).UtcDateTime
}
function Settings { (Snap).settings }
# EditSettings posts the settings the Settings screen would post after $edit (a block that changes $s),
# and returns the settings state the program answers with.
function EditSettings([scriptblock]$edit) {
  $s = Settings
  & $edit $s
  return PostOK '/api/settings' $s
}
function NewRule([string]$kind, [string]$pattern, [string]$cat) {
  [pscustomobject]@{ id = ''; kind = $kind; pattern = $pattern; cat = $cat; enabled = $true; note = 'added by the e2e test' }
}
function AddRule($s, [string]$kind, [string]$pattern, [string]$cat) { $s.rules = @($s.rules) + @(NewRule $kind $pattern $cat) }
function RuleOf($settings, [string]$kind, [string]$pattern) {
  @($settings.rules) | Where-Object { $_.kind -eq $kind -and "$($_.pattern)".ToLower() -eq $pattern.ToLower() } | Select-Object -First 1
}

# Wait-Current waits until Study Guard counts what is in front as $bucket (label matching the regex $label).
function Wait-Current([string]$bucket, [string]$label = '', [double]$sec = 25) {
  WaitFor $sec {
    $s = Snap
    $global:Seen = Cur $s
    if ($s.current.bucket -eq $bucket -and (-not $label -or "$($s.current.now.label)" -match $label)) { $s }
  } "Study Guard to count $bucket$(if ($label) { " ($label)" })" 700
}
# Gain: how many milliseconds each bucket gained over $sec seconds, as a hashtable (plus 'offUsed').
function Gain([double]$sec) {
  $a = Snap
  Start-Sleep -Milliseconds ([int]($sec * 1000))
  $b = Snap
  $h = @{}
  foreach ($k in 'study', 'essential', 'offtask', 'away', 'untracked', 'off') { $h[$k] = (Ms $b $k) - (Ms $a $k) }
  $h['offUsed'] = [long]$b.offUsedMs - [long]$a.offUsedMs
  $h['snap'] = $b
  return $h
}
function GainText($g) { "study +$([math]::Round($g.study/1000))s essential +$([math]::Round($g.essential/1000))s offtask +$([math]::Round($g.offtask/1000))s away +$([math]::Round($g.away/1000))s offUsed +$([math]::Round($g.offUsed/1000))s" }

# ---------- Study Guard processes ----------
# Quit-Agents asks each running copy to save and quit (the named quit event the installer uses), then kills what is left.
function Quit-Agents {
  foreach ($p in @(Get-Process StudyGuard -ErrorAction SilentlyContinue)) {
    try { [System.Threading.EventWaitHandle]::OpenExisting("Global\StudyGuardQuit-$($p.SessionId)").Set() | Out-Null } catch { Say "no quit event for session $($p.SessionId): $($_.Exception.Message)" }
  }
  for ($i = 0; $i -lt 30 -and (Get-Process StudyGuard -ErrorAction SilentlyContinue); $i++) { Start-Sleep -Milliseconds 300 }
  Stop-Agents
}
function Stop-Agents {
  Get-Process StudyGuard -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
  for ($i = 0; $i -lt 20 -and (Get-Process StudyGuard -ErrorAction SilentlyContinue); $i++) { Start-Sleep -Milliseconds 300 }
}
function Wait-Agent([int]$sec = 60) {
  $global:Base = WaitFor $sec { FindBase } 'the local page to answer'
  WaitFor $sec { (Invoke-WebRequest "$global:Base/api/snap" -SkipHttpErrorCheck -TimeoutSec 3).StatusCode -eq 200 } 'counting to start (/api/snap 200)' | Out-Null
  Say "Study Guard answers at $global:Base"
}
function Start-Agent([string]$exe = "$global:SG\StudyGuard.exe") {
  $p = Start-Process -FilePath $exe -PassThru
  Wait-Agent
  return $p
}
function Agent-Proc {
  $me = (Get-Process -Id $PID).SessionId
  Get-Process StudyGuard -ErrorAction SilentlyContinue | Where-Object { $_.SessionId -eq $me } | Select-Object -First 1
}

# Install runs the installer silently and waits for the watchdog and a counting program.
function Install([string]$setup) {
  $p = Start-Process -FilePath (Resolve-Path $setup) -ArgumentList '/S' -Wait -PassThru
  if ($p.ExitCode -ne 0) { throw "installer exit code $($p.ExitCode)" }
  WaitFor 60 { $x = Get-Service StudyGuardWatch -ErrorAction SilentlyContinue; $x -and $x.Status -eq 'Running' } 'the watchdog service' | Out-Null
  Wait-Agent 120
}

# ---------- windows ----------
function Wins([int]$procId = 0) {
  foreach ($l in [E2E]::Windows($procId)) {
    $f = $l.Split('|', 6)
    [pscustomobject]@{ Hwnd = [long]$f[0]; Pid = [int]$f[1]; Class = $f[2]; Visible = $f[3] -eq '1'; Iconic = $f[4] -eq '1'; Title = $f[5] }
  }
}
function Kids([long]$hwnd) {
  foreach ($l in [E2E]::Children($hwnd)) {
    $f = $l.Split('|', 5)
    [pscustomobject]@{ Hwnd = [long]$f[0]; Class = $f[1]; Enabled = $f[2] -eq '1'; Visible = $f[3] -eq '1'; Text = $f[4] }
  }
}
function Fg {
  $f = [E2E]::Foreground().Split('|', 4)
  $p = $null
  try { $p = (Get-Process -Id ([int]$f[1]) -ErrorAction Stop).ProcessName } catch {}
  [pscustomobject]@{ Hwnd = [long]$f[0]; Pid = [int]$f[1]; Class = $f[2]; Title = $f[3]; Proc = $p }
}
function FgText { $f = Fg; "$($f.Proc) '$($f.Title)'" }
function Front([long]$hwnd) {
  $ok = [E2E]::Front($hwnd)
  if (-not $ok) { Say "could not bring $hwnd to the front (front: $(FgText))" }
  return $ok
}
# Study Guard's own windows (block, offline, away, uninstall), each with its buttons and text box.
# Their words are painted, not window text: a window is told apart by its buttons.
function Overlays([int]$procId = 0) {
  $ids = if ($procId) { @($procId) } else { @(Get-Process StudyGuard -ErrorAction SilentlyContinue | ForEach-Object Id) }
  foreach ($i in $ids) {
    foreach ($w in Wins $i) {
      if ($w.Class -ne 'StudyGuardOverlay' -or -not $w.Visible) { continue }
      $k = @(Kids $w.Hwnd)
      [pscustomobject]@{ Hwnd = $w.Hwnd; Pid = $w.Pid; Buttons = @($k | Where-Object Class -eq 'Button'); Edit = ($k | Where-Object Class -eq 'Edit' | Select-Object -First 1)
        Labels = (@($k | Where-Object Class -eq 'Button' | ForEach-Object Text) -join ' / '); Rect = [E2E]::RectOf($w.Hwnd) }
    }
  }
}
function Overlay([string]$labelPattern, [int]$procId = 0) { Overlays $procId | Where-Object { $_.Labels -match $labelPattern } | Select-Object -First 1 }
function OverlayLabels { $o = @(Overlays); if (-not $o.Count) { return 'no Study Guard window' }; ($o | ForEach-Object { "[$($_.Labels)]" }) -join ' ' }
function Button($overlay, [string]$pattern) { $overlay.Buttons | Where-Object { $_.Text -match $pattern } | Select-Object -First 1 }
# PressButton presses a button of the window whose buttons match $overlayPattern, as a click does.
function PressButton([string]$overlayPattern, [string]$buttonPattern) {
  $o = WaitFor 20 { $global:Seen = OverlayLabels; Overlay $overlayPattern } "a Study Guard window with $overlayPattern"
  $b = Button $o $buttonPattern
  if (-not $b) { throw "no button $buttonPattern in [$($o.Labels)]" }
  if (-not [E2E]::Press($b.Hwnd)) { throw "button '$($b.Text)' could not be pressed (greyed?)" }
  return $o
}

# ---------- the tray ----------
function Agent-MainWindow {
  $p = Agent-Proc
  if (-not $p) { throw 'Study Guard is not running in this session' }
  Wins $p.Id | Where-Object Class -eq 'StudyGuardMain' | Select-Object -First 1
}
# Open-TrayMenu does what a right click on the tray icon does (the icon's callback message carrying
# WM_CONTEXTMENU, as the shell sends it), and returns the menu window and its items.
function Open-TrayMenu {
  $m = Agent-MainWindow
  if (-not $m) { throw 'no StudyGuardMain window' }
  $p = Agent-Proc
  [E2E]::MoveTo(700, 500)
  [E2E]::PostMsg($m.Hwnd, 0x8001, (700 -bor (500 -shl 16)), (0x7B -bor (1 -shl 16)))
  $mw = WaitFor 10 { Wins $p.Id | Where-Object { $_.Class -eq '#32768' -and $_.Visible } | Select-Object -First 1 } 'the tray menu to open'
  Start-Sleep -Milliseconds 300
  $items = foreach ($l in [E2E]::MenuItems($mw.Hwnd)) {
    $f = $l.Split('|', 4)
    $r = @($f[2].Split(',') | ForEach-Object { [int]$_ })
    [pscustomobject]@{ Index = [int]$f[0]; State = [uint32]$f[1]; Grayed = (([uint32]$f[1]) -band 3) -ne 0; Rect = $r; Text = $f[3] }
  }
  return [pscustomobject]@{ Window = $mw; Items = @($items) }
}
function Close-TrayMenu {
  $p = Agent-Proc
  [E2E]::Key(0x1B) | Out-Null
  Start-Sleep -Milliseconds 400
  if ($p -and (Wins $p.Id | Where-Object { $_.Class -eq '#32768' -and $_.Visible })) { [E2E]::Key(0x1B) | Out-Null; Start-Sleep -Milliseconds 400 }
}
function Click-MenuItem($menu, [string]$text) {
  $it = $menu.Items | Where-Object { $_.Text -eq $text } | Select-Object -First 1
  if (-not $it) { throw "no menu item '$text' (items: $(($menu.Items | ForEach-Object Text) -join ' | '))" }
  $x = [int](($it.Rect[0] + $it.Rect[2]) / 2); $y = [int](($it.Rect[1] + $it.Rect[3]) / 2)
  [E2E]::ClickAt($x, $y, $false) | Out-Null
  return $it
}

# ---------- test programs (a real window of a real process with the file name a test needs) ----------
$global:AppDir = 'C:\e2e\apps'
function Build-FakeApps {
  New-Item -ItemType Directory -Force $global:AppDir | Out-Null
  $csc = "$env:WINDIR\Microsoft.NET\Framework64\v4.0.30319\csc.exe"
  & $csc /nologo /target:winexe /out:"$global:AppDir\fakeapp.exe" (Join-Path $global:E2EDir 'fakeapp.cs') | Out-Host
  if ($LASTEXITCODE -ne 0) { throw "csc failed ($LASTEXITCODE)" }
  foreach ($n in 'vlc', 'studyapp', 'gameapp') { Copy-Item "$global:AppDir\fakeapp.exe" "$global:AppDir\$n.exe" -Force }
}
# Start-App starts <name>.exe with a window title, brings it to the front, returns @{Proc; Hwnd; Name}.
function Start-App([string]$name, [string]$title) {
  $p = Start-Process -FilePath "$global:AppDir\$name.exe" -ArgumentList "`"$title`"" -PassThru
  $w = WaitFor 20 { Wins $p.Id | Where-Object { $_.Visible -and $_.Title -eq $title } | Select-Object -First 1 } "the $name window"
  $app = [pscustomobject]@{ Proc = $p; Hwnd = $w.Hwnd; Name = $name }
  Front $w.Hwnd | Out-Null
  return $app
}
function Show-App($app) {
  Resume-Input
  if ([E2E]::Iconic($app.Hwnd)) { [E2E]::Front($app.Hwnd) | Out-Null }
  Front $app.Hwnd
}

# Notepad, the real one from Windows.
function Start-Notepad {
  $f = 'C:\e2e\notes.txt'
  New-Item -ItemType Directory -Force 'C:\e2e' | Out-Null
  Set-Content $f 'formulas'
  Start-Process notepad.exe -ArgumentList $f | Out-Null
  $w = WaitFor 20 {
    Get-Process notepad -ErrorAction SilentlyContinue | ForEach-Object { Wins $_.Id } | Where-Object { $_.Visible -and $_.Title -match 'notes' } | Select-Object -First 1
  } 'the Notepad window'
  Front $w.Hwnd | Out-Null
  return [pscustomobject]@{ Hwnd = $w.Hwnd; Pid = $w.Pid; Name = 'notepad' }
}

# ---------- keyboard and mouse ----------
# The jiggler moves the mouse by one pixel every few seconds, so Windows sees someone at the laptop
# (a runner has no one at it). Pause-Input stops it, so the laptop goes idle for real.
$global:NoJiggle = Join-Path $env:RUNNER_TEMP 'e2e-no-jiggle'
function Start-Jiggler {
  Remove-Item $global:NoJiggle -ErrorAction SilentlyContinue
  $global:Jiggler = Start-Process pwsh -ArgumentList '-NoProfile', '-File', (Join-Path $global:E2EDir 'jiggle.ps1'), $global:NoJiggle -PassThru -WindowStyle Hidden
}
function Pause-Input { Set-Content $global:NoJiggle 'stop' }
function Resume-Input { Remove-Item $global:NoJiggle -ErrorAction SilentlyContinue; [E2E]::Jiggle() | Out-Null }

# ---------- time zones ----------
# Pick-Zone: a Windows time zone whose local time now is in [fromH, toH) hours, preferring zones without
# daylight saving; with -Latest, the one whose local time is latest (the shortest wait for what comes next).
function Pick-Zone([double]$fromH, [double]$toH, [switch]$Latest) {
  $utc = [DateTime]::UtcNow
  $best = $null; $bestH = -1
  foreach ($z in [TimeZoneInfo]::GetSystemTimeZones() | Sort-Object { [int]$_.SupportsDaylightSavingTime }, { $_.BaseUtcOffset }) {
    $h = ($utc + $z.GetUtcOffset($utc)).TimeOfDay.TotalHours
    if ($h -lt $fromH -or $h -ge $toH) { continue }
    if (-not $Latest) { return $z }
    if ($h -gt $bestH + 0.001) { $best = $z; $bestH = $h }
  }
  return $best
}

function Set-Zone($z) {
  & tzutil /s $z.Id
  if ($LASTEXITCODE -ne 0) { throw "tzutil /s '$($z.Id)' failed" }
  [TimeZoneInfo]::ClearCachedData()
  Say "time zone $($z.Id) ($($z.BaseUtcOffset)); local time now $([DateTime]::Now.ToString('HH:mm:ss'))"
}

# ---------- Chrome for Testing with the installed extension ----------
$global:CdpPort = 9222
$env:CDP_PORT = "$global:CdpPort"
function Get-CfT {
  if ($env:CHROME -and (Test-Path $env:CHROME)) { return $env:CHROME }
  $j = Invoke-RestMethod 'https://googlechromelabs.github.io/chrome-for-testing/last-known-good-versions-with-downloads.json'
  $st = $j.channels.Stable
  $url = ($st.downloads.chrome | Where-Object { $_.platform -eq 'win64' }).url
  Say "Chrome for Testing $($st.version)"
  Invoke-WebRequest $url -OutFile "$env:RUNNER_TEMP\cft.zip"
  Expand-Archive "$env:RUNNER_TEMP\cft.zip" -DestinationPath "$env:RUNNER_TEMP\cft" -Force
  $exe = (Get-ChildItem "$env:RUNNER_TEMP\cft" -Recurse -Filter chrome.exe | Select-Object -First 1).FullName
  $env:CHROME = $exe
  return $exe
}
function Start-Sites {
  # A throw-away certificate, so the sites also answer on https (Chrome is told to accept it).
  $pfx = 'C:\e2e\sites.pfx'
  New-Item -ItemType Directory -Force 'C:\e2e' | Out-Null
  if (-not (Test-Path $pfx)) {
    $c = New-SelfSignedCertificate -DnsName 'localhost' -CertStoreLocation Cert:\CurrentUser\My -NotAfter (Get-Date).AddDays(3)
    Export-PfxCertificate -Cert $c -FilePath $pfx -Password (ConvertTo-SecureString 'e2e' -AsPlainText -Force) | Out-Null
  }
  $global:Sites = Start-Process node -ArgumentList (Join-Path $global:E2EDir 'sites.js'), '8099', $pfx, 'e2e' -PassThru -WindowStyle Hidden `
    -RedirectStandardOutput "$global:Out\sites-out.txt" -RedirectStandardError "$global:Out\sites-err.txt"
  WaitFor 15 { (Invoke-WebRequest 'http://127.0.0.1:8099/' -SkipHttpErrorCheck -TimeoutSec 2).StatusCode -eq 200 } 'the test web sites' | Out-Null
  WaitFor 15 { (Invoke-WebRequest 'https://127.0.0.1:8099/' -SkipCertificateCheck -SkipHttpErrorCheck -TimeoutSec 2).StatusCode -eq 200 } 'the test web sites on https' | Out-Null
}
function Start-Chrome([string]$firstUrl) {
  $prof = Join-Path $env:RUNNER_TEMP ('cft-' + [guid]::NewGuid().ToString('n'))
  $a = @("--user-data-dir=`"$prof`"", "--load-extension=`"$global:SG\extension`"", '--no-first-run', '--no-default-browser-check',
    '--disable-search-engine-choice-screen', '--test-type', '--disable-session-crashed-bubble', "--remote-debugging-port=$global:CdpPort",
    '--host-resolver-rules="MAP * 127.0.0.1:8099,EXCLUDE 127.0.0.1,EXCLUDE localhost"', '--ignore-certificate-errors',
    '--disable-features=HttpsUpgrades,HttpsFirstBalancedModeAutoEnable,HttpsFirstModeV2ForTypicallySecureUsers,PrivacySandboxSettings4',
    '--window-position=30,30', '--window-size=1400,900', "`"$firstUrl`"")
  Start-Process -FilePath $env:CHROME -ArgumentList $a | Out-Null
  WaitFor 40 { @(Cdp list).Count -ge 1 } 'Chrome to answer on its debugging port' | Out-Null
}
function Stop-Chrome {
  Get-Process chrome -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $env:CHROME } | Stop-Process -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 800
}
function B64([string]$s) { 'b64:' + [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($s)) }
function Cdp {
  $o = & node (Join-Path $global:E2EDir 'cdp.js') @args 2>&1 | Select-Object -Last 1
  $r = $null
  try { $r = "$o" | ConvertFrom-Json } catch { throw "cdp $($args[0]): $o" }
  if ($r -and ($r.PSObject.Properties.Name -contains 'error')) { throw "cdp $($args[0]): $($r.error)" }
  return $r
}
function Js([string]$tab, [string]$expr) { (Cdp eval $tab (B64 $expr)).value }
function SwJs([string]$expr) { (Cdp sweval (B64 $expr)).value }
function Pill([string]$tab) { Cdp pill $tab }
function ChromeWindow {
  $ids = @(Get-Process chrome -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $env:CHROME } | ForEach-Object Id)
  foreach ($w in Wins) {
    if ($ids -contains $w.Pid -and $w.Visible -and $w.Class -eq 'Chrome_WidgetWin_1' -and $w.Title) { return $w }
  }
  return $null
}
# Tab opens a tab for $url, makes it the active tab, puts Chrome in front, returns the tab id.
function Tab([string]$url) {
  $t = Cdp open $url
  Cdp activate $t.id | Out-Null
  $w = WaitFor 15 { ChromeWindow } 'a Chrome window'
  Resume-Input
  Front $w.Hwnd | Out-Null
  return $t.id
}
function Focus-Tab([string]$id) {
  Cdp activate $id | Out-Null
  $w = WaitFor 15 { ChromeWindow } 'a Chrome window'
  Resume-Input
  Front $w.Hwnd | Out-Null
}
function Close-Tab([string]$id) { try { Cdp close $id | Out-Null } catch {} }
function TabUrl([string]$id) { (@(Cdp list) | Where-Object id -eq $id | Select-Object -First 1).url }
function Go([string]$id, [string]$url) { Cdp navigate $id $url | Out-Null }
# Wait-Pill waits for the pill on tab $id to satisfy $cond (given the pill as $args[0]); returns the pill.
function Wait-Pill([string]$id, [scriptblock]$cond, [string]$what, [double]$sec = 20) {
  WaitFor $sec { $p = Pill $id; $global:Seen = (J $p); if ($p.present -and (& $cond $p)) { $p } } $what 800
}
$global:BlockPage = "chrome-extension://$($global:ExtId)/block.html"
function BlockPageInfo([string]$id) {
  $v = Js $id "JSON.stringify({url: location.href, cls: document.body.className, reason: document.getElementById('reason').textContent, what: document.getElementById('what').textContent, ends: document.getElementById('ends').textContent, studied: document.getElementById('studied').textContent, untilk: document.getElementById('untilk').textContent, until: document.getElementById('until').textContent, pass: document.getElementById('pass').textContent, passShown: getComputedStyle(document.getElementById('pass')).display !== 'none', back: document.getElementById('back').textContent, mark: getComputedStyle(document.getElementById('markbox')).display !== 'none', host: document.getElementById('url').textContent})"
  return $v | ConvertFrom-Json
}
# ExtNumbers: what the extension itself gets back from Study Guard for the tabs it reports now
# (a real /ext/report from the extension's service worker).
function ExtNumbers {
  $v = SwJs "collect().then(r => post(port || 47615, JSON.stringify(r))).then(a => JSON.stringify(a ? {studyMin: a.studyMin, studyMs: a.studyMs, offUsedMin: a.offUsedMin, offUsedMs: a.offUsedMs, offLeftMin: a.offLeftMin, limitMin: a.limitMin, passLeftSec: a.passLeftSec, passesLeft: a.passesLeft, watchOnly: a.watchOnly, blocking: a.blocking, blockReason: a.blockReason, tabs: a.tabs} : null))"
  if (-not $v -or $v -eq 'null') { throw 'the extension got no answer from Study Guard' }
  return $v | ConvertFrom-Json
}

# Real Google Chrome windows Study Guard opened (its pages open in Chrome --app=...): the command lines.
function AppWindows {
  @(Get-CimInstance Win32_Process -Filter "Name = 'chrome.exe'" | Where-Object { $_.CommandLine -match '--app=' } | ForEach-Object { $_.CommandLine })
}
# SGAppWindow: the visible window of Study Guard's own page in (real) Google Chrome.
function SGAppWindow {
  $ids = @(Get-CimInstance Win32_Process -Filter "Name = 'chrome.exe'" | Where-Object { $_.ExecutablePath -ne $env:CHROME } | ForEach-Object { [int]$_.ProcessId })
  Wins | Where-Object { $ids -contains $_.Pid -and $_.Visible -and $_.Class -eq 'Chrome_WidgetWin_1' -and $_.Title } | Select-Object -First 1
}
function Close-AppWindows {
  Get-CimInstance Win32_Process -Filter "Name = 'chrome.exe'" | Where-Object { $_.ExecutablePath -ne $env:CHROME } |
    ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
}

function Save-Diag([string]$name) {
  $safe = $name -replace '[^A-Za-z0-9_-]', '_'
  try { Copy-Item "$global:DataDir\state.json" (Join-Path $global:Out "$global:Job-$safe-state.json") -ErrorAction SilentlyContinue } catch {}
  try { if ($global:Base) { (Snap) | ConvertTo-Json -Depth 12 | Set-Content (Join-Path $global:Out "$global:Job-$safe-snap.json") } } catch {}
}
function Save-Logs {
  Get-Content "$env:ProgramData\StudyGuard\service.log" -ErrorAction SilentlyContinue | Set-Content (Join-Path $global:Out "$global:Job-service-log.txt")
  Get-ChildItem $global:DataDir -Filter '*.log' -ErrorAction SilentlyContinue | ForEach-Object { Get-Content $_.FullName | Set-Content (Join-Path $global:Out "$global:Job-agent-$($_.Name).txt") }
}
