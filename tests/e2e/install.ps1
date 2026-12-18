# End-to-end: install, first run, the watchdog service, and uninstall, with the real release build.
# Run from the repository root on a Windows runner: pwsh tests/e2e/install.ps1 -Setup <path to StudyGuard-Setup-x.y.z.exe>
param([Parameter(Mandatory = $true)][string]$Setup)
. "$PSScriptRoot\lib.ps1" -Job install
$want = (Get-Content installer\VERSION -Raw).Trim()
Say "my session $([E2E]::MySession()), console session $([E2E]::WTSGetActiveConsoleSessionId()), Windows $([Environment]::OSVersion.VersionString)"
Start-Jiggler

$global:installed = $false
Test 'I01' 'Silent install puts the program, the watchdog service, the Chrome rules and the start-up entry in place' {
  $p = Start-Process -FilePath (Resolve-Path $Setup) -ArgumentList '/S' -Wait -PassThru
  Assert ($p.ExitCode -eq 0) "installer exit code $($p.ExitCode)"
  foreach ($f in 'StudyGuard.exe', 'sgsvc.exe', 'extension\manifest.json', 'uninstall.exe') { Assert (Test-Path "$SG\$f") "missing $f" }
  $s = WaitFor 30 { $x = Get-Service StudyGuardWatch -ErrorAction SilentlyContinue; if ($x -and $x.Status -eq 'Running') { $x } } 'the watchdog service to run'
  Assert ($s.StartType -eq 'Automatic') "service start type $($s.StartType)"
  $pol = Get-ItemProperty 'HKLM:\SOFTWARE\Policies\Google\Chrome'
  Assert ($pol.IncognitoModeAvailability -eq 1 -and $pol.BrowserGuestModeEnabled -eq 0 -and $pol.BrowserAddPersonEnabled -eq 0) 'Chrome rules not set'
  Assert ((Get-ItemProperty 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Run').StudyGuard) 'start-up entry missing'
  WaitFor 30 { Test-Path "$AliveDir\installed" } 'the watchdog to mark the install' | Out-Null
  $global:installed = $true
  "installed $want; service Running/Automatic"
}

Test 'I02' 'First run opens the Setup screen (#setup) by itself' {
  Assert $installed 'not installed'
  $cmd = WaitFor 90 {
    Get-CimInstance Win32_Process | Where-Object { $_.CommandLine -match '127\.0\.0\.1:4761[5-7]/#setup' } | Select-Object -First 1
  } 'a browser window with the #setup page'
  $agents = Get-Process StudyGuard -ErrorAction SilentlyContinue | ForEach-Object { "$($_.Id)@session$($_.SessionId)" }
  "$($cmd.Name) opened: $($cmd.CommandLine.Substring([Math]::Max(0, $cmd.CommandLine.IndexOf('--app')))) (agents: $($agents -join ', '))"
}
Close-AppWindows

Test 'I03' 'The installed program answers on its local page, counting the watch-only first day' {
  $global:Base = WaitFor 60 { $b = FindBase; if ($b -and (Invoke-WebRequest "$b/api/snap" -SkipHttpErrorCheck -TimeoutSec 3).StatusCode -eq 200) { $b } } 'a program that counts'
  $info = Api '/api/info'
  Assert ($info.version -eq $want) "version $($info.version), want $want"
  $s = Snap
  Assert ($s.watchOnly -eq $true) 'the first day is not watch-only'
  Assert ($s.day -match '^\d{4}-\d{2}-\d{2}$') "day '$($s.day)'"
  "version $($info.version), session $($info.session), day $($s.day), watch-only, service running: $($info.serviceRunning)"
}

Test 'I04' 'The watchdog writes v2 heartbeats and sees the program up' {
  $f = WaitFor 60 {
    $n = Get-ChildItem $AliveDir -Filter '*.log' -ErrorAction SilentlyContinue | Sort-Object LastWriteTime | Select-Object -Last 1
    if ($n -and (Select-String -Path $n.FullName -Pattern '^\d+ up -?\d+ (\d{4}-\d{2}-\d{2}|-)$' -Quiet)) { $n }
  } 'an "up" heartbeat'
  $lines = @(Get-Content $f.FullName -Tail 5)
  foreach ($l in $lines) { Assert ($l -match '^\d+ (up|hung|down|none) -?\d+ (\d{4}-\d{2}-\d{2}|-)$') "not a v2 heartbeat line: '$l'" }
  $age = ((Get-Date) - $f.LastWriteTime).TotalSeconds
  Assert ($age -lt 30) "newest heartbeat is $([int]$age) s old"
  "last: $($lines[-1])"
}

Test 'I05' 'The watchdog starts the program again after it is killed' {
  $before = @(Get-Process StudyGuard -ErrorAction SilentlyContinue)
  Assert $before.Count 'program not running before the test'
  $before | Stop-Process -Force
  $t0 = Get-Date
  $now = WaitFor 150 { Get-Process StudyGuard -ErrorAction SilentlyContinue | Where-Object { $before.Id -notcontains $_.Id } | Select-Object -First 1 } 'a new StudyGuard.exe' 2000
  "back after $([int]((Get-Date) - $t0).TotalSeconds) s (pid $($now.Id), session $($now.SessionId))"
}

Test 'I06' 'The watchdog replaces a frozen program (no answer for over 60 s) and logs it' {
  Add-Type -TypeDefinition @"
using System; using System.Runtime.InteropServices;
public static class Freeze {
  [DllImport("ntdll.dll")] public static extern int NtSuspendProcess(IntPtr h);
  [DllImport("kernel32.dll", SetLastError=true)] public static extern IntPtr OpenProcess(uint access, bool inherit, int pid);
}
"@ -ErrorAction SilentlyContinue
  $before = WaitFor 60 { Get-Process StudyGuard -ErrorAction SilentlyContinue | Select-Object -First 1 } 'a running program'
  WaitFor 60 { FindBase } 'its page' | Out-Null
  Start-Sleep -Seconds 25 # the watchdog sees it answer first
  $h = [Freeze]::OpenProcess(0x0800, $false, $before.Id)
  Assert ($h -ne [IntPtr]::Zero) 'could not open the program'
  [Freeze]::NtSuspendProcess($h) | Out-Null
  $t0 = Get-Date
  WaitFor 180 { (Get-Process StudyGuard -ErrorAction SilentlyContinue | Where-Object { $_.Id -ne $before.Id }) -and -not (Get-Process -Id $before.Id -ErrorAction SilentlyContinue) } 'the frozen program to be replaced' 3000 | Out-Null
  Assert (Select-String -Path "$env:ProgramData\StudyGuard\service.log" -Pattern 'restarting it' -Quiet) 'the restart was not logged'
  "replaced after $([int]((Get-Date) - $t0).TotalSeconds) s; logged"
}
Close-AppWindows

# The uninstall confirmation window of a running uninstaller: its process and window.
function ConfirmWindow([int]$sec = 60) {
  $p = WaitFor $sec { Get-CimInstance Win32_Process -Filter "Name = 'StudyGuard.exe'" | Where-Object { $_.CommandLine -like '*--confirm-uninstall*' } | Select-Object -First 1 } 'the uninstall confirmation program'
  $o = WaitFor 30 { Overlay 'Remove' $p.ProcessId } 'the uninstall confirmation window'
  return [pscustomobject]@{ Pid = [int]$p.ProcessId; Win = $o }
}

Test 'I07' 'Uninstall asks first: Remove stays greyed with a countdown, and "Keep it" keeps everything' {
  $u = Start-Process -FilePath "$SG\uninstall.exe" -ArgumentList "/S _?=$SG" -PassThru
  $c = ConfirmWindow
  $remove = Button $c.Win '^Remove'
  $keep = Button $c.Win 'Keep'
  Assert $remove "no Remove button (buttons: $($c.Win.Labels))"
  Assert $keep "no Keep it button (buttons: $($c.Win.Labels))"
  Assert $c.Win.Edit 'no box to type the sentence in'
  Assert (-not $remove.Enabled) 'Remove is not greyed at first'
  Assert ($remove.Text -match '\bin \d:\d\d$') "Remove shows no 'in 0:57' countdown: '$($remove.Text)'"
  Assert ($remove.Text -notmatch '\b0\d:') "countdown with a leading zero: '$($remove.Text)'"
  # The box takes typing at once (it has the keyboard and the hint "Type the sentence above").
  Assert $c.Win.Edit.Enabled 'the text box is greyed; it should take typing from the start'
  [E2E]::ButtonClick($remove.Hwnd) # a click on the greyed button does nothing
  Start-Sleep -Seconds 2
  Assert (Get-Process -Id $c.Pid -ErrorAction SilentlyContinue) 'the greyed Remove button closed the window'
  Assert ([E2E]::Press($keep.Hwnd)) 'could not press Keep it'
  Assert ($u.WaitForExit(60000)) 'the uninstaller did not finish after Keep it'
  Assert ($u.ExitCode -ne 0) 'the uninstaller went ahead after Keep it'
  foreach ($f in 'StudyGuard.exe', 'sgsvc.exe', 'uninstall.exe') { Assert (Test-Path "$SG\$f") "$f removed after Keep it" }
  Assert ((Get-Service StudyGuardWatch).Status -eq 'Running') 'watchdog stopped after Keep it'
  "greyed: '$($remove.Text)'; Keep it -> uninstaller exit $($u.ExitCode), all kept"
}

Test 'I08' 'Uninstall after the 60-second wait and the typed sentence removes Study Guard and keeps the study record; Remove stays greyed until the sentence matches' {
  Assert (Test-Path "$DataDir\state.json") 'no study record to keep'
  # anything left by a failed I07
  Get-CimInstance Win32_Process | Where-Object { $_.CommandLine -like '*--confirm-uninstall*' -or $_.Name -in 'uninstall.exe', 'Au_.exe' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
  Start-Sleep 2
  $u = Start-Process -FilePath "$SG\uninstall.exe" -ArgumentList "/S _?=$SG" -PassThru
  $c = ConfirmWindow
  $t0 = Get-Date
  # The countdown ends ("Remove" without "in 0:57"), but with the box empty Remove stays greyed.
  $remove = WaitFor 75 { $o = Overlay 'Remove' $c.Pid; $b = Button $o '^Remove$'; if ($b) { $b } } 'the countdown to end' 1000
  $waited = [int]((Get-Date) - $t0).TotalSeconds
  Assert ($waited -ge 45) "the countdown ended after only $waited s"
  Start-Sleep -Seconds 1
  $o = Overlay 'Remove' $c.Pid
  Assert (-not (Button $o '^Remove$').Enabled) 'Remove is on with the box empty'
  # A wrong sentence: still greyed, and a click does nothing.
  [E2E]::SetText($o.Edit.Hwnd, 'remove it')
  Start-Sleep -Seconds 1
  $o = Overlay 'Remove' $c.Pid
  $b = Button $o '^Remove$'
  Assert (-not $b.Enabled) 'Remove turned on for a wrong sentence'
  [E2E]::ButtonClick($b.Hwnd)
  Start-Sleep -Seconds 2
  Assert (Get-Process -Id $c.Pid -ErrorAction SilentlyContinue) 'a wrong sentence was accepted'
  # The sentence: Remove turns on.
  [E2E]::SetText($o.Edit.Hwnd, $Sentence)
  $remove = WaitFor 10 { $o = Overlay 'Remove' $c.Pid; $b = Button $o '^Remove$'; if ($b -and $b.Enabled) { $b } } 'Remove to turn on for the sentence' 500
  Assert ([E2E]::Press($remove.Hwnd)) 'could not press Remove'
  Assert ($u.WaitForExit(120000)) 'the uninstaller did not finish'
  Assert ($u.ExitCode -eq 0) "uninstaller exit code $($u.ExitCode)"
  WaitFor 20 { -not (Get-Service StudyGuardWatch -ErrorAction SilentlyContinue) } 'the service to go' | Out-Null
  foreach ($f in 'StudyGuard.exe', 'sgsvc.exe', 'extension') { Assert (-not (Test-Path "$SG\$f")) "$f still there" }
  Assert (-not (Get-ItemProperty 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Run').StudyGuard) 'start-up entry still there'
  $pol = Get-ItemProperty 'HKLM:\SOFTWARE\Policies\Google\Chrome' -ErrorAction SilentlyContinue
  Assert (-not ($pol -and $null -ne $pol.IncognitoModeAvailability)) 'Chrome rules still set'
  Assert (-not (Get-Process StudyGuard -ErrorAction SilentlyContinue)) 'StudyGuard.exe still running'
  Assert (Test-Path "$DataDir\state.json") 'the study record was removed'
  "countdown over after $waited s; greyed while empty and for a wrong sentence; on for the sentence; removed (exit 0); record kept"
}

Get-Content "$env:ProgramData\StudyGuard\service.log" -ErrorAction SilentlyContinue | Set-Content (Join-Path $Out 'install-service-log.txt')
Get-Content "$DataDir\*.log" -ErrorAction SilentlyContinue | Set-Content (Join-Path $Out 'install-agent-log.txt')
Finish
