# Takes the Study Guard screenshots on a Windows runner (Windows PowerShell 5.1).
# Expects: Study Guard installed, the sgtest build at $TestExe, Chrome for Testing at $env:CHROME.
# Writes PNGs named <scenario>__<screen>__<size>.png to $Out, plus _failures.txt, _states.json and _index.txt.
# One failed picture never stops the run: it is listed in _failures.txt.
param(
  [Parameter(Mandatory = $true)][string]$TestExe,
  [Parameter(Mandatory = $true)][string]$Out,
  [string]$Only = '',          # comma-separated scenario names (default: all)
  [int]$Parallel = 3
)
$ErrorActionPreference = 'Stop'
$Out = (New-Item -ItemType Directory -Force $Out).FullName
$SG = 'C:\Program Files\Study Guard'
$failures = New-Object System.Collections.Generic.List[string]
$logFile = Join-Path $Out '_log.txt'
function Say($m) { $l = "$(Get-Date -Format 'HH:mm:ss') $m"; Write-Host $l; Add-Content -Path $logFile -Value $l }
function Fail($what, $why) { $failures.Add("$what : $why"); Say "FAILED $what : $why" }
function SaveFailures { Set-Content -Path (Join-Path $Out '_failures.txt') -Value ($failures -join "`r`n") }
# Any error nobody caught: note it with its line and go on with the next statement.
trap { Fail 'capture.ps1' "$($_.Exception.Message) at line $($_.InvocationInfo.ScriptLineNumber)"; SaveFailures; continue }

Add-Type -ReferencedAssemblies System.Drawing -TypeDefinition @"
using System; using System.Collections.Generic; using System.Drawing; using System.Drawing.Imaging;
using System.Runtime.InteropServices; using System.Text;
public static class Shot {
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
  [DllImport("user32.dll")] static extern int GetSystemMetrics(int i);
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int L, T, R, B; }
  [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern IntPtr FindWindow(string c, string n);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern IntPtr FindWindowEx(IntPtr p, IntPtr a, string c, string n);
  delegate bool EnumProc(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc f, IntPtr l);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll")] static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] static extern IntPtr GetDC(IntPtr h);
  [DllImport("user32.dll")] static extern int ReleaseDC(IntPtr h, IntPtr dc);
  [DllImport("gdi32.dll", SetLastError=true)] static extern bool BitBlt(IntPtr d, int x, int y, int w, int h, IntPtr s, int sx, int sy, int op);
  [StructLayout(LayoutKind.Sequential, CharSet=CharSet.Unicode)]
  public struct DEVMODE {
    [MarshalAs(UnmanagedType.ByValTStr, SizeConst=32)] public string dmDeviceName;
    public short dmSpecVersion, dmDriverVersion, dmSize, dmDriverExtra; public int dmFields;
    public int dmPositionX, dmPositionY, dmDisplayOrientation, dmDisplayFixedOutput;
    public short dmColor, dmDuplex, dmYResolution, dmTTOption, dmCollate;
    [MarshalAs(UnmanagedType.ByValTStr, SizeConst=32)] public string dmFormName;
    public short dmLogPixels; public int dmBitsPerPel, dmPelsWidth, dmPelsHeight, dmDisplayFlags, dmDisplayFrequency;
    public int dmICMMethod, dmICMIntent, dmMediaType, dmDitherType, dmReserved1, dmReserved2, dmPanningWidth, dmPanningHeight;
  }
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern bool EnumDisplaySettings(string d, int mode, ref DEVMODE dm);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int ChangeDisplaySettings(ref DEVMODE dm, int flags);
  public static int SetResolution(int w, int h) {
    var dm = new DEVMODE(); dm.dmSize = (short)Marshal.SizeOf(typeof(DEVMODE));
    if (!EnumDisplaySettings(null, -1, ref dm)) return -99;
    dm.dmPelsWidth = w; dm.dmPelsHeight = h; dm.dmFields = 0x80000 | 0x100000;
    return ChangeDisplaySettings(ref dm, 0);
  }
  public static Rectangle Screen() { return new Rectangle(0, 0, GetSystemMetrics(0), GetSystemMetrics(1)); }
  public static Rectangle Rect(IntPtr h) { RECT r; GetWindowRect(h, out r); return Rectangle.FromLTRB(r.L, r.T, r.R, r.B); }
  public static void Save(Rectangle r, string path) {
    r.Intersect(Screen());
    if (r.Width <= 0 || r.Height <= 0) throw new Exception("nothing on the screen there");
    // BitBlt with CAPTUREBLT, so layered (see-through) windows such as the overlays are in the picture.
    // (Graphics.CopyFromScreen refuses SourceCopy|CaptureBlt on .NET Framework.)
    using (var b = new Bitmap(r.Width, r.Height, PixelFormat.Format32bppRgb)) {
      using (var g = Graphics.FromImage(b)) {
        IntPtr dst = g.GetHdc(); IntPtr src = GetDC(IntPtr.Zero);
        try {
          if (!BitBlt(dst, 0, 0, r.Width, r.Height, src, r.X, r.Y, 0x00CC0020 | 0x40000000)) throw new Exception("BitBlt failed " + Marshal.GetLastWin32Error());
        } finally { ReleaseDC(IntPtr.Zero, src); g.ReleaseHdc(dst); }
      }
      b.Save(path, ImageFormat.Png);
    }
  }
  // The notification area of the taskbar, widened to the left so the icons beside it show too.
  public static Rectangle Tray() {
    IntPtr t = FindWindow("Shell_TrayWnd", null);
    if (t == IntPtr.Zero) throw new Exception("no taskbar");
    Rectangle bar = Rect(t);
    IntPtr n = FindWindowEx(t, IntPtr.Zero, "TrayNotifyWnd", null);
    Rectangle nr = n == IntPtr.Zero ? new Rectangle(bar.Right - 300, bar.Top, 300, bar.Height) : Rect(n);
    int left = Math.Max(bar.Left, nr.Left - 160);
    return Rectangle.FromLTRB(left, bar.Top, bar.Right, bar.Bottom);
  }
  // Visible top-level windows of a process: "hwnd|class|title|left,top,right,bottom".
  public static List<string> Windows(int pid) {
    var outp = new List<string>();
    EnumWindows((h, l) => {
      uint p; GetWindowThreadProcessId(h, out p);
      if (p == pid && IsWindowVisible(h)) {
        var c = new StringBuilder(256); GetClassName(h, c, 256);
        var t = new StringBuilder(512); GetWindowText(h, t, 512);
        var r = Rect(h);
        if (r.Width > 20 && r.Height > 20) outp.Add(h.ToInt64() + "|" + c + "|" + t + "|" + r.Left + "," + r.Top + "," + r.Right + "," + r.Bottom);
      }
      return true;
    }, IntPtr.Zero);
    return outp;
  }
  public static void Front(long h) { SetForegroundWindow(new IntPtr(h)); }
}
"@
[Shot]::SetProcessDPIAware() | Out-Null

function Desktop($file) {
  try { [Shot]::Save([Shot]::Screen(), (Join-Path $Out $file)) } catch { Fail $file $_.Exception.Message }
}
function Region($rect, $file) {
  try { [Shot]::Save($rect, (Join-Path $Out $file)) } catch { Fail $file $_.Exception.Message }
}

# ---------- the program ----------
$base = $null
function FindBase {
  foreach ($port in 47615, 47616, 47617) {
    try { Invoke-RestMethod "http://127.0.0.1:$port/api/info" -TimeoutSec 3 | Out-Null; return "http://127.0.0.1:$port" } catch {}
  }
  return $null
}
function TestGet($op) { Invoke-RestMethod "$base/api/test/$op" -TimeoutSec 15 }
function TestPost($op, $body) {
  Invoke-RestMethod "$base/api/test/$op" -Method Post -ContentType 'application/json' -Body ($body | ConvertTo-Json -Compress) -TimeoutSec 20
}
function Scenario($name) {
  $st = TestPost 'scenario' @{ name = $name }
  $deadline = (Get-Date).AddSeconds(90)
  while ($st.state -eq 'queued' -or $st.state -eq 'running') {
    if ((Get-Date) -gt $deadline) { throw "scenario $name still $($st.state) after 90 s" }
    Start-Sleep -Milliseconds 500
    $st = TestGet 'status'
  }
  if ($st.state -ne 'done') { throw "scenario $name : $($st.state) $($st.error)" }
  Say "scenario $name ready in $($st.tookMs) ms ($($st.ticks) made-up ticks) $($st.note)"
  Start-Sleep -Seconds 3 # let the loop draw the tray and windows
}
function Fg($what) { TestPost 'fg' @{ fg = $what } | Out-Null }

# ---------- headless Chrome pictures ----------
$Chrome = $env:CHROME
$jobs = New-Object System.Collections.Generic.List[object]
function WaitJobs($max) {
  while ($jobs.Count -gt $max) {
    $done = $null
    foreach ($j in $jobs) { if ($j.P.HasExited) { $done = $j; break } }
    if ($done) { $jobs.Remove($done) | Out-Null; CheckJob $done; continue }
    $old = $jobs[0]
    if (((Get-Date) - $old.Started).TotalSeconds -gt 60) {
      try { $old.P.Kill() } catch {}
      $jobs.Remove($old) | Out-Null
      if ($old.Tries -lt 4) { Say "retrying $($old.Name): took over 60 s"; $retry.Add($old) } else { Fail $old.Name 'Chrome took over 60 s, 4 tries' }
      continue
    }
    Start-Sleep -Milliseconds 150
  }
}
$retry = New-Object System.Collections.Generic.List[object]
function CheckJob($j) {
  $f = Join-Path $Out $j.Name
  $why = ''
  if (-not (Test-Path $f)) { $why = "no picture (Chrome exit code $($j.P.ExitCode))" }
  elseif ((Get-Item $f).Length -lt 3000) { $why = "picture only $((Get-Item $f).Length) bytes" }
  if ($why) {
    $logf = Join-Path $j.Profile 'chrome_debug.log'
    if (Test-Path $logf) {
      $tail = Get-Content $logf -Tail 6 -ErrorAction SilentlyContinue | Where-Object { $_ -match 'ERROR|FATAL|screenshot' }
      if ($tail) { Add-Content -Path $logFile -Value ("   chrome log, $($j.Name): " + ($tail -join ' / ')) }
    }
    if ($j.Tries -lt 4) { Say "retrying $($j.Name): $why"; $retry.Add($j) } else { Fail $j.Name "$why, 4 tries" }
  }
  Remove-Item -Recurse -Force $j.Profile -ErrorAction SilentlyContinue
}
function Headless($name, $url, $w, $h, $extra, [int]$tries) {
  WaitJobs ($Parallel - 1)
  $prof = Join-Path $env:RUNNER_TEMP ('hp-' + [guid]::NewGuid().ToString('n'))
  $file = Join-Path $Out $name
  Remove-Item $file -ErrorAction SilentlyContinue
  $a = @('--headless=new', "--user-data-dir=`"$prof`"", '--no-first-run', '--no-default-browser-check', '--disable-gpu',
    '--enable-logging', '--log-level=1',
    '--hide-scrollbars', '--disable-extensions', "--window-size=$w,$h", '--virtual-time-budget=7000', "--screenshot=`"$file`"") + $extra + @("`"$url`"")
  $p = Start-Process -FilePath $Chrome -ArgumentList $a -PassThru -WindowStyle Hidden
  $jobs.Add([pscustomobject]@{ P = $p; Name = $name; Profile = $prof; Started = Get-Date; Url = $url; W = $w; H = $h; X = $extra; Tries = $tries + 1 })
}
# Waits for every headless picture, taking again (one at a time) those that came out missing.
function FinishHeadless {
  WaitJobs 0
  while ($retry.Count -gt 0) {
    $next = $retry[0]
    $retry.RemoveAt(0)
    Headless $next.Name $next.Url $next.W $next.H $next.X ([int]$next.Tries)
    WaitJobs 0
  }
}
$sizes = @(
  @{ n = '1366'; w = 1366; h = 768; x = @() },
  @{ n = '1920'; w = 1920; h = 1080; x = @() },
  @{ n = '1366-x1.5'; w = 1366; h = 768; x = @('--force-device-scale-factor=1.5') },
  @{ n = '1366-dark'; w = 1366; h = 768; x = @('--force-dark-mode', '--blink-settings=preferredColorScheme=0') },
  @{ n = '1366-full'; w = 1366; h = 2600; x = @() }
)

# ---------- headful Chrome (extension, app window) ----------
$extDir = Join-Path $SG 'extension'
$extId = 'mpjmllbhmpechdoodebpebolclkgpbel'
function StopChrome {
  Get-Process chrome -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $Chrome } | Stop-Process -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 800
}
function Headful($prof, $urls, $extra) {
  $a = @("--user-data-dir=`"$prof`"", "--load-extension=`"$extDir`"", '--no-first-run', '--no-default-browser-check',
    '--disable-search-engine-choice-screen', '--test-type', '--start-maximized', '--disable-session-crashed-bubble') + $extra + ($urls | ForEach-Object { "`"$_`"" })
  Start-Process -FilePath $Chrome -ArgumentList $a | Out-Null
}
function ChromeWindow {
  foreach ($p in Get-Process chrome -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $Chrome }) {
    foreach ($w in [Shot]::Windows($p.Id)) {
      $f = $w.Split('|')
      if ($f[1] -eq 'Chrome_WidgetWin_1' -and $f[2] -ne '') { return , $f }
    }
  }
  return $null
}

# Waits (up to $sec seconds) until the CfT window's title is a loaded page's, not a bare address or "Untitled".
function WaitLoaded($sec) {
  $deadline = (Get-Date).AddSeconds($sec)
  while ((Get-Date) -lt $deadline) {
    $w = ChromeWindow
    if ($w -and $w[2] -notmatch '^(Untitled|127\.0\.0\.1|New Tab|about:blank)' ) { Start-Sleep -Seconds 2; return $w[2] }
    Start-Sleep -Milliseconds 500
  }
  $w = ChromeWindow
  if ($w) { return "still '$($w[2])' after $sec s" } else { return "no window after $sec s" }
}
# Windows 11 hides new tray icons in the overflow; show Study Guard's on the taskbar itself.
function PromoteTray {
  try {
    Get-ChildItem 'HKCU:\Control Panel\NotifyIconSettings' -ErrorAction Stop | ForEach-Object {
      $v = Get-ItemProperty $_.PSPath
      if ($v.ExecutablePath -like '*StudyGuard*' -and $v.IsPromoted -ne 1) {
        Set-ItemProperty $_.PSPath -Name IsPromoted -Value 1 -Type DWord
        Say "tray icon promoted ($($_.PSChildName))"
      }
    }
  } catch { Say "tray icon not promoted: $($_.Exception.Message)" }
}

# ---------- Study Guard's own windows ----------
function OurWindows {
  $out = @()
  foreach ($p in Get-Process StudyGuard -ErrorAction SilentlyContinue) {
    foreach ($w in [Shot]::Windows($p.Id)) { $out += , $w.Split('|') }
  }
  return , $out
}
function Slug($s) { (($s.ToLower() -replace '[^a-z0-9]+', '-').Trim('-')) }
function NativeWindows($scen, $tag) {
  $ws = OurWindows
  if ($ws.Count -eq 0) { Fail "$scen native $tag" 'no Study Guard window is showing'; return }
  Desktop "$scen`__native-$tag`__desktop.png"
  foreach ($w in $ws) {
    $r = $w[3].Split(',') | ForEach-Object { [int]$_ }
    $rect = [System.Drawing.Rectangle]::FromLTRB($r[0], $r[1], $r[2], $r[3])
    $n = Slug $w[2]
    if (-not $n) { $n = Slug $w[1] }
    Region $rect "$scen`__native-$tag-$n`__window.png"
  }
}

# =====================================================================
Say "screen before: $([Shot]::Screen())"
# A clean desktop: close browsers the installer or the image left open (not Chrome for Testing) and minimize the rest.
Get-Process chrome, msedge -ErrorAction SilentlyContinue | Where-Object { $_.Path -ne $Chrome } | Stop-Process -Force -ErrorAction SilentlyContinue
try { (New-Object -ComObject Shell.Application).MinimizeAll() } catch { Say "could not minimize windows: $($_.Exception.Message)" }
Start-Sleep -Seconds 2
$base = FindBase
for ($i = 0; -not $base -and $i -lt 60; $i++) { Start-Sleep -Seconds 2; $base = FindBase }
if (-not $base) { throw 'Study Guard is not answering' }
for ($i = 0; $i -lt 60; $i++) { try { TestGet 'status' | Out-Null; break } catch { Start-Sleep -Seconds 1 } }
$all = TestGet 'scenarios'
$names = @($all | ForEach-Object { $_.name })
if ($Only) { $names = @($Only.Split(',') | ForEach-Object { $_.Trim() }) }
Say "Study Guard at $base; scenarios: $($names -join ', ')"
$routes = @('today', 'week', 'check', 'check-yesterday', 'list', 'settings', 'setup', 'help', 'focus', 'offline')
$states = [ordered]@{}
$index = New-Object System.Collections.Generic.List[string]
foreach ($s in $all) { $index.Add("$($s.name): $($s.about)") }
$yesterday = (Get-Date).AddHours(-4).AddDays(-1).ToString('yyyy-MM-dd')

foreach ($scen in $names) {
  try { Scenario $scen } catch { Fail "scenario $scen" $_.Exception.Message; continue }
  try {
    $snapDay = (Invoke-RestMethod "$base/api/snap" -TimeoutSec 5).day
    if ($snapDay) { $yesterday = ([datetime]::ParseExact($snapDay, 'yyyy-MM-dd', $null)).AddDays(-1).ToString('yyyy-MM-dd') }
  } catch {}
  try { $states[$scen] = TestGet 'state' } catch { Fail "$scen state" $_.Exception.Message }

  # Every screen, every size.
  foreach ($r in $routes) {
    $hash = $r
    if ($r -eq 'check-yesterday') { $hash = "check/$yesterday" }
    foreach ($sz in $sizes) {
      Headless "$scen`__$r`__$($sz.n).png" "$base/#$hash" $sz.w $sz.h $sz.x 0
    }
  }
  try { FinishHeadless } catch { Fail "$scen headless" "$($_.Exception.Message) at line $($_.InvocationInfo.ScriptLineNumber)" }

  # The desktop and the tray as this scenario leaves them.
  Desktop "$scen`__desktop__screen.png"
  $icon = ''
  try { $icon = (TestGet 'state').tray } catch {}
  PromoteTray; Start-Sleep -Milliseconds 800
  Region ([Shot]::Tray()) "$scen`__tray-$icon`__crop.png"

  # Native windows that this scenario shows by itself.
  switch ($scen) {
    'offline-timer' { NativeWindows $scen 'offline' }
    'offline-check' { NativeWindows $scen 'offline-check' }
    'away-prompt' { NativeWindows $scen 'away' }
  }
  # The block window over an off-task program, and the other tray states.
  try {
    switch ($scen) {
      'blocked' { Fg 'offtask-app'; Start-Sleep -Seconds 5; NativeWindows $scen 'block'; Fg 'study'; Start-Sleep -Seconds 4 }
      'focus-block' { Fg 'offtask-app'; Start-Sleep -Seconds 5; NativeWindows $scen 'block'; Fg 'study'; Start-Sleep -Seconds 4 }
      'normal-day' {
        Fg 'offtask-web'; Start-Sleep -Seconds 3; Region ([Shot]::Tray()) "$scen`__tray-$((TestGet 'state').tray)`__crop.png"
        Fg 'study'; Start-Sleep -Seconds 2
        # (idle comes last, after the Chrome shots: coming back from it raises the away prompt)
      }
      'near-limit' {
        Fg 'offtask-app'; Start-Sleep -Seconds 1; Region ([Shot]::Tray()) "$scen`__tray-$((TestGet 'state').tray)`__crop.png"
        Fg 'study'; Start-Sleep -Seconds 2
      }
    }
  } catch { Fail "$scen extra states" $_.Exception.Message }

  # Chrome with the extension: the off-task strip, the block page, the popup; and the app window.
  $ext = @{ 'watch-only-review' = 'strip'; 'near-limit' = 'strip'; 'pass-open' = 'strip'; 'normal-day' = 'strip'; 'blocked' = 'block-page'; 'focus-block' = 'block-page' }
  if ($ext.ContainsKey($scen)) {
    try {
      Fg 'essential' # Chrome in front would be checked against the made-up tab
      StopChrome
      $prof = Join-Path $env:RUNNER_TEMP ('ext-' + [guid]::NewGuid().ToString('n'))
      Headful $prof @('https://en.wikipedia.org/wiki/Cricket') @()
      $t = WaitLoaded 25; Say "wikipedia: $t"
      Start-Sleep -Seconds 3
      Desktop "$scen`__ext-$($ext[$scen])-wikipedia__desktop.png"
      if ($scen -eq 'normal-day' -or $scen -eq 'blocked') {
        Headful $prof @('https://www.youtube.com/') @()
        Start-Sleep -Seconds 4; $t = WaitLoaded 20; Say "youtube: $t"; Start-Sleep -Seconds 3
        Desktop "$scen`__ext-$($ext[$scen])-youtube__desktop.png"
      }
      if ($scen -eq 'normal-day') {
        Headful $prof @("chrome-extension://$extId/popup.html") @()
        Start-Sleep -Seconds 4
        Desktop "$scen`__ext-popup__desktop.png"
      }
      StopChrome
      if ($scen -eq 'normal-day' -or $scen -eq 'blocked') {
        $prof2 = Join-Path $env:RUNNER_TEMP ('app-' + [guid]::NewGuid().ToString('n'))
        Start-Process -FilePath $Chrome -ArgumentList @("--user-data-dir=`"$prof2`"", '--no-first-run', '--no-default-browser-check', '--test-type',
          '--window-position=60,40', '--window-size=1280,860', "--app=$base/#today") | Out-Null
        $t = WaitLoaded 30; Say "app window: $t"
        $w = ChromeWindow
        if ($w) {
          $r = $w[3].Split(',') | ForEach-Object { [int]$_ }
          Region ([System.Drawing.Rectangle]::FromLTRB($r[0], $r[1], $r[2], $r[3])) "$scen`__app-window__window.png"
        } else { Fail "$scen app window" 'no Chrome window found' }
        StopChrome
      }
      Fg 'study'
    } catch { Fail "$scen extension" $_.Exception.Message; StopChrome }
  }
  if ($scen -eq 'normal-day') {
    try { Fg 'idle'; Start-Sleep -Seconds 3; PromoteTray; Start-Sleep -Milliseconds 800; Region ([Shot]::Tray()) "$scen`__tray-$((TestGet 'state').tray)`__crop.png"; Fg 'study' }
    catch { Fail "$scen idle tray" $_.Exception.Message }
  }
  SaveFailures
}

# The uninstall confirmation, while its button waits and after.
try {
  $u = Start-Process -FilePath (Join-Path $SG 'StudyGuard.exe') -ArgumentList '--confirm-uninstall' -PassThru
  Start-Sleep -Seconds 4
  foreach ($w in [Shot]::Windows($u.Id)) {
    $f = $w.Split('|'); $r = $f[3].Split(',') | ForEach-Object { [int]$_ }
    Region ([System.Drawing.Rectangle]::FromLTRB($r[0], $r[1], $r[2], $r[3])) "uninstall__native-confirm-waiting__window.png"
  }
  Desktop 'uninstall__native-confirm-waiting__desktop.png'
  Start-Sleep -Seconds 60
  foreach ($w in [Shot]::Windows($u.Id)) {
    $f = $w.Split('|'); $r = $f[3].Split(',') | ForEach-Object { [int]$_ }
    Region ([System.Drawing.Rectangle]::FromLTRB($r[0], $r[1], $r[2], $r[3])) "uninstall__native-confirm-ready__window.png"
  }
  $u | Stop-Process -Force -ErrorAction SilentlyContinue
} catch { Fail 'uninstall window' $_.Exception.Message }

$states | ConvertTo-Json -Depth 6 | Set-Content (Join-Path $Out '_states.json')
$files = Get-ChildItem $Out -Filter *.png | Sort-Object Name
$index.Add('')
$index.Add("$($files.Count) pictures:")
foreach ($f in $files) { $index.Add($f.Name) }
Set-Content (Join-Path $Out '_index.txt') ($index -join "`r`n")
SaveFailures
Say "done: $($files.Count) pictures, $($failures.Count) failures"
