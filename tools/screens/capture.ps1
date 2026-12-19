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

  // ---- the tray icon, through Study Guard's own tray window (class StudyGuardMain, icon id 1) ----
  [DllImport("user32.dll")] static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
  [DllImport("user32.dll")] static extern bool SetCursorPos(int x, int y);
  [StructLayout(LayoutKind.Sequential)] struct NOTIFYICONIDENTIFIER { public int cbSize; public IntPtr hWnd; public uint uID; public Guid guidItem; }
  [DllImport("shell32.dll")] static extern int Shell_NotifyIconGetRect(ref NOTIFYICONIDENTIFIER id, out RECT r);
  public static IntPtr TrayOwner() { return FindWindow("StudyGuardMain", null); }
  // TrayMessage sends what Windows sends when the icon is clicked: WM_APP+1 with the mouse message
  // (NOTIFYICON_VERSION_4: the message in the low word, the icon id in the high word).
  public static bool TrayMessage(int mouseMsg) {
    IntPtr h = TrayOwner();
    if (h == IntPtr.Zero) return false;
    return PostMessage(h, 0x8001, IntPtr.Zero, new IntPtr(mouseMsg | (1 << 16)));
  }
  public static void CancelMenu() { IntPtr h = TrayOwner(); if (h != IntPtr.Zero) PostMessage(h, 0x001F /*WM_CANCELMODE*/, IntPtr.Zero, IntPtr.Zero); }
  public static Rectangle TrayIcon() {
    var id = new NOTIFYICONIDENTIFIER(); id.cbSize = Marshal.SizeOf(typeof(NOTIFYICONIDENTIFIER)); id.hWnd = TrayOwner(); id.uID = 1;
    RECT r;
    if (id.hWnd == IntPtr.Zero || Shell_NotifyIconGetRect(ref id, out r) != 0) return Rectangle.Empty;
    return Rectangle.FromLTRB(r.L, r.T, r.R, r.B);
  }
  public static void Cursor(int x, int y) { SetCursorPos(x, y); }
  // MouseTo: a real mouse move (input, not only the cursor's place), as a hand on the mouse makes: the
  // taskbar shows an icon's tooltip only after such moves over it.
  [DllImport("user32.dll")] static extern void mouse_event(uint f, int dx, int dy, uint d, IntPtr e);
  public static void MouseTo(int x, int y) {
    var s = Screen();
    mouse_event(0x0001 | 0x8000, (int)((x * 65535L) / Math.Max(1, s.Width - 1)), (int)((y * 65535L) / Math.Max(1, s.Height - 1)), 0, IntPtr.Zero);
  }
  // Tooltip: the box of the tooltip showing now (a visible tooltips_class32 window, or the XAML popup the
  // Windows 11 taskbar uses) near (nx, ny), or Rectangle.Empty. Its text is Study Guard's tooltip when the pointer is on its icon.
  public static Rectangle Tooltip(int nx, int ny) {
    Rectangle found = Rectangle.Empty;
    EnumWindows((h, l) => {
      if (!IsWindowVisible(h)) return true;
      var c = new StringBuilder(256); GetClassName(h, c, 256);
      string k = c.ToString();
      if (k == "tooltips_class32" || k == "Xaml_WindowedPopupClass") {
        var r = Rect(h);
        bool near = Math.Abs((r.Left + r.Right) / 2 - nx) < 500 && Math.Abs((r.Top + r.Bottom) / 2 - ny) < 250;
        if (near && r.Width > 8 && r.Height > 8 && r.Width < 900 && r.Height < 400) found = found.IsEmpty ? r : Rectangle.Union(found, r);
      }
      return true;
    }, IntPtr.Zero);
    return found;
  }

  // Blank: true when (below skipTop pixels) nearly every sampled pixel has one colour: a page that never drew.
  public static bool Blank(string path, int skipTop) {
    using (var b = new Bitmap(path)) {
      int top = Math.Min(Math.Max(0, skipTop), b.Height - 1);
      int sx = Math.Max(1, b.Width / 64), sy = Math.Max(1, (b.Height - top) / 64);
      Color c0 = b.GetPixel(b.Width / 2, top + (b.Height - top) / 2);
      int n = 0, same = 0;
      for (int y = top; y < b.Height; y += sy)
        for (int x = 0; x < b.Width; x += sx) {
          Color c = b.GetPixel(x, y); n++;
          if (Math.Abs(c.R - c0.R) + Math.Abs(c.G - c0.G) + Math.Abs(c.B - c0.B) < 12) same++;
        }
      return n > 0 && same >= n * 0.99;
    }
  }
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
  elseif ([Shot]::Blank($f, 0)) { $why = 'blank picture (the page never drew)'; Remove-Item $f -Force }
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

# FullPage: the whole page, however long (the Rules page runs past 2600 px), through the DevTools protocol in
# a headless Chrome of its own (port 9334): the window is made as tall as the page, then one picture. It
# replaces the headless --screenshot picture of the same name only when it worked.
function FullPage($name, $url, [int]$w) {
  $prof = Join-Path $env:RUNNER_TEMP ('fp-' + [guid]::NewGuid().ToString('n'))
  $tmp = Join-Path $env:RUNNER_TEMP ('fp-' + [guid]::NewGuid().ToString('n') + '.png')
  $a = @('--headless=new', "--user-data-dir=`"$prof`"", '--no-first-run', '--no-default-browser-check', '--disable-gpu', '--hide-scrollbars',
    '--disable-extensions', "--window-size=$w,900", '--remote-debugging-port=9334', 'about:blank')
  $p = $null
  $old = $env:CDP_PORT
  try {
    $p = Start-Process -FilePath $Chrome -ArgumentList $a -PassThru -WindowStyle Hidden
    $env:CDP_PORT = '9334'
    $t = $null
    for ($i = 0; $i -lt 40 -and -not $t; $i++) { try { $t = Cdp open 'about:blank' } catch { Start-Sleep -Milliseconds 500 } }
    if (-not $t) { throw 'headless Chrome did not answer on port 9334' }
    Cdp navigate $t.id $url | Out-Null # the address has a #: through Page.navigate, not /json/new
    $t = Cdp wait '127.0.0.1' 20
    Start-Sleep -Seconds 2 # the page's first /api/state and drawing
    $r = Cdp fullshot $t.id $tmp $w
    Move-Item $tmp (Join-Path $Out $name) -Force
    Checked $name
    Say "  $name`: the whole page, $($r.height) px tall"
  } catch { Fail "$name (whole page)" $_.Exception.Message }
  finally {
    $env:CDP_PORT = $old
    if ($p) { try { $p.Kill() } catch {} }
    Start-Sleep -Milliseconds 500
    Remove-Item -Recurse -Force $prof -ErrorAction SilentlyContinue
    Remove-Item $tmp -Force -ErrorAction SilentlyContinue
  }
}

# ---------- headful Chrome with the extension, on local pages ----------
# The extension pictures never depend on the internet: tools/screens/sites.js serves stand-ins for the pages
# (YouTube, Wikipedia, a claude.ai study page) on 127.0.0.1, and Chrome for Testing is told to send those
# host names there. Each picture waits for its page to have loaded (through the DevTools protocol) and for
# the pill or block page to show what the scenario should show; otherwise it is listed as a failure, never
# saved white.
$extDir = Join-Path $SG 'extension'
$extId = 'mpjmllbhmpechdoodebpebolclkgpbel'
$SitesPort = 8099
$CdpPort = 9333
$env:CDP_PORT = "$CdpPort"
$env:EXT_ID = $extId
$ShotJs = Join-Path $PSScriptRoot 'shot.js'
$Sites = $null
$StudyUrl = 'https://claude.ai/artifact/7f3c2a91-quant'
$VideoUrl = 'https://www.youtube.com/watch?v=Xq3j9'
$WikiUrl = 'https://en.wikipedia.org/wiki/Reserve_Bank_of_India'
function StartSites {
  try {
    $pfx = Join-Path $env:RUNNER_TEMP 'screens-sites.pfx'
    if (-not (Test-Path $pfx)) {
      $c = New-SelfSignedCertificate -DnsName 'localhost' -CertStoreLocation Cert:\CurrentUser\My -NotAfter (Get-Date).AddDays(2)
      Export-PfxCertificate -Cert $c -FilePath $pfx -Password (ConvertTo-SecureString 'screens' -AsPlainText -Force) | Out-Null
    }
    # No console window (it would show in the desktop pictures).
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = (Get-Command node).Source
    $psi.Arguments = "`"$PSScriptRoot\sites.js`" $SitesPort `"$pfx`" screens"
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $script:Sites = [System.Diagnostics.Process]::Start($psi)
    for ($i = 0; $i -lt 40; $i++) {
      try {
        if ((Invoke-WebRequest "http://127.0.0.1:$SitesPort/" -UseBasicParsing -TimeoutSec 2).StatusCode -eq 200) {
          Say "local test pages on 127.0.0.1:$SitesPort"
          # The stand-ins for youtube.com and claude.ai are https in Chrome: say whether https answers too.
          $probe = "require('https').get({host:'127.0.0.1',port:$SitesPort,path:'/',servername:'claude.ai',headers:{host:'claude.ai'},rejectUnauthorized:false},r=>console.log('https '+r.statusCode)).on('error',e=>console.log('https error: '+e.message))"
          Say "local test pages, https check: $(& node -e $probe 2>&1)"
          return
        }
      } catch {}
      Start-Sleep -Milliseconds 500
    }
    Fail 'local test pages' "tools/screens/sites.js is not answering on $SitesPort"
  } catch { Fail 'local test pages' $_.Exception.Message }
}
function B64([string]$s) { 'b64:' + [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($s)) }
# Cdp runs tools/screens/shot.js; it throws with shot.js's own reason when that fails.
function Cdp {
  $ErrorActionPreference = 'Continue'
  $o = & node $ShotJs @args | Select-Object -Last 1
  $r = $null
  try { $r = "$o" | ConvertFrom-Json } catch { throw "shot.js $($args[0]): $o" }
  if ($r -and ($r.PSObject.Properties.Name -contains 'error')) { throw "shot.js $($args[0]): $($r.error)" }
  return $r
}
function StopChrome {
  Get-Process chrome -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $Chrome } | Stop-Process -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 800
}
# ExtChrome starts Chrome for Testing with the extension on $url and waits for it to answer.
function ExtChrome($url) {
  StopChrome
  $prof = Join-Path $env:RUNNER_TEMP ('ext-' + [guid]::NewGuid().ToString('n'))
  $a = @("--user-data-dir=`"$prof`"", "--load-extension=`"$extDir`"", '--no-first-run', '--no-default-browser-check',
    '--disable-search-engine-choice-screen', '--test-type', '--start-maximized', '--disable-session-crashed-bubble', "--remote-debugging-port=$CdpPort",
    "--host-resolver-rules=`"MAP * 127.0.0.1:$SitesPort,EXCLUDE 127.0.0.1,EXCLUDE localhost`"", '--ignore-certificate-errors', '--disable-quic',
    '--disable-features=HttpsUpgrades,HttpsFirstBalancedModeAutoEnable,HttpsFirstModeV2ForTypicallySecureUsers,PrivacySandboxSettings4,Translate',
    "`"$url`"")
  Start-Process -FilePath $Chrome -ArgumentList $a | Out-Null
  $answered = $false
  for ($i = 0; $i -lt 60; $i++) {
    try {
      $ts = @(Cdp targets)
      # The first address of a freshly started Chrome can stay at about:blank and never load (seen on the
      # runner, like the blank app window): navigate the first tab there through the DevTools protocol.
      $first = $ts | Where-Object { $_.type -eq 'page' -and $_.url -notmatch '^chrome' } | Select-Object -First 1
      $answered = $true
      if ($first) { Start-Sleep -Milliseconds 800; Cdp navigate $first.id $url | Out-Null; return }
    } catch {}
    Start-Sleep -Milliseconds 500
  }
  if ($answered) { return }
  throw 'Chrome for Testing did not answer on its debugging port'
}
# Page waits for a loaded tab whose address has $part (and puts it in front): its id.
function Page($part, [int]$sec = 30) {
  $t = Cdp wait $part $sec
  Cdp front $t.id | Out-Null
  Say "  page loaded: '$($t.title)' $($t.url)"
  return $t.id
}
# Checked keeps a picture only if it isn't blank (it moves a blank one aside, into _blank\).
function Checked($file, [int]$skipTop = 0) {
  $f = Join-Path $Out $file
  if (-not (Test-Path $f)) { Fail $file 'no picture'; return }
  if ([Shot]::Blank($f, $skipTop)) {
    $d = New-Item -ItemType Directory -Force (Join-Path $Out '_blank')
    Move-Item $f (Join-Path $d.FullName $file) -Force
    Fail $file 'blank picture (moved to _blank\)'
  }
}
function PillShots($scen, $id, $site, $level) {
  $p = Cdp waitpill $id 20 $level
  # About 3 s after it shows, so its move aside from page buttons (re-checked as the page settles) has run.
  Start-Sleep -Seconds 3
  $p = Cdp pill $id
  Say "  pill on $site`: $($p.level) '$($p.full)' at x $([int]$p.rect.x), y $([int]$p.rect.y)"
  Cdp hover $id | Out-Null
  Desktop "$scen`__ext-pill-$site-open__desktop.png"
  Cdp pillshot $id (Join-Path $Out "$scen`__ext-pill-$site-open__crop.png") 40 2 | Out-Null
  Checked "$scen`__ext-pill-$site-open__crop.png"
  Cdp away $id | Out-Null
  Cdp waitopen $id 12 false | Out-Null
  Desktop "$scen`__ext-pill-${site}__desktop.png"
  Cdp pillshot $id (Join-Path $Out "$scen`__ext-pill-${site}__crop.png") 40 2 | Out-Null
  Checked "$scen`__ext-pill-${site}__crop.png"
}
function BlockShots($scen, $id, $site, $cls) {
  Cdp navigate $id $(if ($site -eq 'youtube') { $VideoUrl } else { $WikiUrl }) | Out-Null
  $b = Page 'block.html' 20
  $deadline = (Get-Date).AddSeconds(15)
  $got = ''
  while ((Get-Date) -lt $deadline) {
    $got = (Cdp eval $b (B64 'document.body.className')).value
    if ($got -eq $cls) { break }
    Start-Sleep -Milliseconds 400
  }
  if ($got -ne $cls) { throw "block page is '$got', not '$cls'" }
  Start-Sleep -Seconds 1
  Desktop "$scen`__ext-block-page-${site}__desktop.png"
  Cdp elshot $b 'main.card' (Join-Path $Out "$scen`__ext-block-page-${site}__card.png") 24 1.5 | Out-Null
  Checked "$scen`__ext-block-page-${site}__card.png"
  return $b
}
function PopupShots($scen, $id) {
  Cdp front $id | Out-Null
  $how = 'toolbar'
  try { Cdp sweval (B64 'chrome.action.openPopup().then(() => "open")') | Out-Null; $pp = Cdp wait 'popup.html' 10 }
  catch {
    Say "  popup from the toolbar didn't open ($($_.Exception.Message)); opening popup.html in a tab"
    $how = 'tab'
    $pp = Cdp open "chrome-extension://$extId/popup.html"
    $pp = Cdp wait 'popup.html' 10
  }
  Start-Sleep -Seconds 2 # its numbers come from the next report
  $st = (Cdp eval $pp.id (B64 'document.getElementById("state").textContent')).value
  if ($st -ne 'Connected') { throw "popup says '$st'" }
  if ($how -eq 'toolbar') { Desktop "$scen`__ext-popup__desktop.png" }
  Cdp elshot $pp.id 'body' (Join-Path $Out "$scen`__ext-popup__crop.png") 0 2 | Out-Null
  Checked "$scen`__ext-popup__crop.png"
}
# ExtShots: the pill, the block page and the popup for one scenario. A study page is opened first, so the
# extension has seen it ("Back to Profit and loss…" on the block page).
$extPlan = @{
  'normal-day' = @{ pill = 'neutral'; wiki = 'neutral'; popup = $true; drag = $true }
  'watch-only-review' = @{ pill = 'amber' }
  'near-limit' = @{ pill = 'amber'; popup = $true }
  'pass-open' = @{ pill = 'amber'; popup = $true }
  'over-limit-remind' = @{ pill = 'amber'; popup = $true } # remind mode: amber, nothing is blocked (B10)
  'blocked' = @{ block = 'limit' }
  'focus-block' = @{ block = 'focus' }
}
function ExtShots($scen) {
  if (-not $extPlan.ContainsKey($scen)) { return }
  $plan = $extPlan[$scen]
  try {
    # Chrome in front, showing the tab its real extension reports (not a made-up window: with Calculator in
    # front, the tray showed the essential dot beside a live YouTube page, B18).
    Fg 'chrome-ext'
    ExtChrome $StudyUrl
    $id = Page 'claude.ai/artifact' 40
    Start-Sleep -Seconds 3 # a report or two: the extension sees the study page
    if ($plan.block) {
      $b = BlockShots $scen $id 'youtube' $plan.block
      Cdp navigate $b $StudyUrl | Out-Null
      $id = Page 'claude.ai/artifact' 20
      Start-Sleep -Seconds 2
      BlockShots $scen $id 'wikipedia' $plan.block | Out-Null
    } else {
      Cdp navigate $id $VideoUrl | Out-Null
      $id = Page 'youtube.com/watch' 30
      PillShots $scen $id 'youtube' $plan.pill
      TrayShots $scen '-live-youtube'
      if ($plan.popup) { try { PopupShots $scen $id } catch { Fail "$scen popup" $_.Exception.Message } }
      if ($plan.wiki) {
        Cdp front $id | Out-Null
        Cdp navigate $id $WikiUrl | Out-Null
        $id = Page 'wikipedia.org/wiki' 30
        PillShots $scen $id 'wikipedia' $plan.wiki
        if ($plan.drag) {
          # Dragged to the left, then the page loaded again: the pill comes back where it was left.
          Cdp drag $id -700 -320 | Out-Null
          Cdp reload $id | Out-Null
          Start-Sleep -Seconds 1
          $id = Page 'wikipedia.org/wiki' 30
          $p = Cdp waitpill $id 20 any
          Say "  dragged pill after reload at x $([int]$p.rect.x), y $([int]$p.rect.y)"
          Desktop "$scen`__ext-pill-wikipedia-dragged__desktop.png"
        }
      }
    }
  } catch { Fail "$scen extension" "$($_.Exception.Message) at line $($_.InvocationInfo.ScriptLineNumber)" }
  StopChrome
  Fg 'study'
}

# ---------- the app window, opened the way a person opens it: a click on the tray icon ----------
# The test build doesn't open Chrome windows by itself; POST /api/test/realopen lets this one through. Study
# Guard then starts the installed Google Chrome (not Chrome for Testing), as it would for the person.
function AppWindows {
  $ids = @(Get-Process chrome, msedge -ErrorAction SilentlyContinue | Where-Object { $_.Path -ne $Chrome } | ForEach-Object { $_.Id })
  $out = @()
  foreach ($pid_ in $ids) {
    foreach ($w in [Shot]::Windows($pid_)) { $f = $w.Split('|'); if ($f[1] -eq 'Chrome_WidgetWin_1' -and $f[2]) { $out += , $f } }
  }
  return , $out
}
function CloseAppWindows {
  Get-Process chrome, msedge -ErrorAction SilentlyContinue | Where-Object { $_.Path -ne $Chrome } | Stop-Process -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 800
}
function AppWindowFromTray($scen) {
  try {
    CloseAppWindows
    TestPost 'realopen' @{ on = $true } | Out-Null
    $icon = [Shot]::TrayIcon()
    if (-not $icon.IsEmpty) {
      # The tray menu first (a right click), then Escape.
      [Shot]::Cursor($icon.X + [int]($icon.Width / 2), $icon.Y + [int]($icon.Height / 2))
      [Shot]::TrayMessage(0x007B) | Out-Null # WM_CONTEXTMENU
      Start-Sleep -Milliseconds 900
      $r = [System.Drawing.Rectangle]::FromLTRB($icon.X - 320, $icon.Y - 360, $icon.Right + 120, [Shot]::Screen().Bottom)
      Region $r "$scen`__tray-menu__crop.png"
      [Shot]::CancelMenu()
      Start-Sleep -Milliseconds 500
    } else { Say "  the tray icon's place is unknown: no menu picture" }
    if (-not [Shot]::TrayMessage(0x0202)) { throw "Study Guard's tray window wasn't found" } # WM_LBUTTONUP: a click on the icon
    $deadline = (Get-Date).AddSeconds(30)
    $w = $null; $title = ''
    while ((Get-Date) -lt $deadline) {
      foreach ($x in (AppWindows)) { if ($x[2] -match 'Study Guard') { $w = $x } ; $title = $x[2] }
      if ($w -and $w[2] -notmatch '127\.0\.0\.1') { break }
      $w = $null
      Start-Sleep -Milliseconds 500
    }
    $opened = ((TestGet 'state').opened) -join ', '
    if (-not $w) { throw "no loaded Study Guard window after 30 s (last Chrome title '$title'; opened: $opened)" }
    Say "  app window from the tray: '$($w[2])' (opened: $opened)"
    Start-Sleep -Seconds 2
    [Shot]::Front([long]$w[0])
    Start-Sleep -Milliseconds 600
    $r = $w[3].Split(',') | ForEach-Object { [int]$_ }
    Region ([System.Drawing.Rectangle]::FromLTRB($r[0], $r[1], $r[2], $r[3])) "$scen`__app-window-from-tray__window.png"
    Checked "$scen`__app-window-from-tray__window.png" 80
  } catch { Fail "$scen app window from the tray" $_.Exception.Message }
  try { TestPost 'realopen' @{ on = $false } | Out-Null } catch {}
  CloseAppWindows
}

# TrayShots: the tray as it is now, and with the pointer over the icon (its tooltip).
function TrayShots($scen, $tag) {
  $st = $null
  try { $st = TestGet 'state' } catch {}
  $icon = if ($st) { $st.tray } else { 'unknown' }
  PromoteTray; Start-Sleep -Milliseconds 800
  Region ([Shot]::Tray()) "$scen`__tray-$icon$tag`__crop.png"
  $ic = [Shot]::TrayIcon()
  if (-not $ic.IsEmpty) {
    # The tooltip shows only after real mouse moves over the icon and a hover delay: move onto it in small
    # steps, then wait (up to 6 s) for the tooltip window itself before the picture, so it is in the crop.
    $cx = $ic.X + [int]($ic.Width / 2); $cy = $ic.Y + [int]($ic.Height / 2)
    [Shot]::MouseTo($cx - 40, $cy); Start-Sleep -Milliseconds 200
    for ($k = 4; $k -ge 0; $k--) { [Shot]::MouseTo($cx - 8 * $k, $cy); Start-Sleep -Milliseconds 80 }
    $tip = [System.Drawing.Rectangle]::Empty
    $deadline = (Get-Date).AddSeconds(6)
    while ((Get-Date) -lt $deadline) {
      Start-Sleep -Milliseconds 300
      $tip = [Shot]::Tooltip($cx, $cy)
      if (-not $tip.IsEmpty) { break }
      [Shot]::MouseTo($cx + 1, $cy); Start-Sleep -Milliseconds 50; [Shot]::MouseTo($cx, $cy)
    }
    $t = [Shot]::Tray()
    $r = [System.Drawing.Rectangle]::FromLTRB([Math]::Max(0, $ic.X - 360), [Math]::Max(0, $t.Top - 120), $t.Right, $t.Bottom)
    if (-not $tip.IsEmpty) {
      Start-Sleep -Milliseconds 400 # let its fade-in finish
      $tip = [Shot]::Tooltip($cx, $cy)
      if (-not $tip.IsEmpty) { $r = [System.Drawing.Rectangle]::Union($r, [System.Drawing.Rectangle]::FromLTRB($tip.Left - 16, $tip.Top - 16, $tip.Right + 16, $tip.Bottom)) }
      Say "  tray tooltip window at $tip"
    } else { Say "  tray tooltip window didn't show within 6 s (the crop has no tooltip; its text is below)" }
    Region $r "$scen`__tray-$icon$tag-hover__crop.png"
    [Shot]::MouseTo(400, 300)
    [Shot]::Cursor(400, 300)
  }
  if ($st) { Say "  tray $icon$tag, tooltip: $(($st.tip -replace "`n", ' / '))" }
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
StartSites
# 'list' (Rules scrolled to the sites) is left out: headless Chrome draws it blank after the scroll, and the
# full-page Rules picture (settings, 1366-full, taken whole through the DevTools protocol) shows every list.
$routes = @('today', 'week', 'check', 'check-yesterday', 'settings', 'setup', 'help', 'focus', 'offline')
# Scenarios made for one state of the extension need only the screen that shows that state.
$routesFor = @{ 'over-limit-remind' = @('today', 'check') }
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

  # First what runs out: the tray and the extension while a pass (5 min) or a focus block still runs.
  try {
    TrayShots $scen ''
    switch ($scen) {
      # A pass while an off-task page is in front, and away (no input for a while; idle comes back as a prompt
      # in normal-day, so that one is taken last there).
      'pass-open' { Fg 'offtask-web'; Start-Sleep -Seconds 3; TrayShots $scen '-on-offtask'; Fg 'study'; Start-Sleep -Seconds 2 }
      'focus-block' { Fg 'offtask-web'; Start-Sleep -Seconds 3; TrayShots $scen '-on-offtask'; Fg 'study'; Start-Sleep -Seconds 2 }
    }
  } catch { Fail "$scen tray" $_.Exception.Message }
  ExtShots $scen
  if ($scen -eq 'first-run' -or $scen -eq 'normal-day' -or $scen -eq 'blocked') { AppWindowFromTray $scen }

  # Every screen, every size.
  $rs = $routes
  if ($routesFor.ContainsKey($scen)) { $rs = $routesFor[$scen] }
  foreach ($r in $rs) {
    $hash = $r
    if ($r -eq 'check-yesterday') { $hash = "check/$yesterday" }
    foreach ($sz in $sizes) {
      Headless "$scen`__$r`__$($sz.n).png" "$base/#$hash" $sz.w $sz.h $sz.x 0
    }
  }
  try { FinishHeadless } catch { Fail "$scen headless" "$($_.Exception.Message) at line $($_.InvocationInfo.ScriptLineNumber)" }
  # Rules in full: every list, to its end (headless --screenshot stops at 2600 px).
  if ($rs -contains 'settings') { FullPage "$scen`__settings__1366-full.png" "$base/#settings" 1366 }

  # The desktop as this scenario leaves it.
  Desktop "$scen`__desktop__screen.png"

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
        Fg 'offtask-web'; Start-Sleep -Seconds 3; TrayShots $scen '-on-offtask'
        Fg 'essential'; Start-Sleep -Seconds 3; TrayShots $scen '-on-calculator'
        Fg 'study'; Start-Sleep -Seconds 2
      }
      'near-limit' {
        Fg 'offtask-app'; Start-Sleep -Seconds 2; TrayShots $scen '-on-offtask'
        Fg 'study'; Start-Sleep -Seconds 2
      }
    }
  } catch { Fail "$scen extra states" $_.Exception.Message }
  if ($scen -eq 'normal-day') {
    try { Fg 'idle'; Start-Sleep -Seconds 3; TrayShots $scen '-idle'; Fg 'study' }
    catch { Fail "$scen idle tray" $_.Exception.Message }
  }
  SaveFailures
}
if ($Sites) { try { $Sites | Stop-Process -Force -ErrorAction SilentlyContinue } catch {} }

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
