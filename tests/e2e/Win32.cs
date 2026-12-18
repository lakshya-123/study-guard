// Win32 helpers for the end-to-end tests (loaded by lib.ps1 with Add-Type). Everything here acts on the
// real desktop the test runs on: real windows, real input, the real tray.
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;

public static class E2E {
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int L, T, R, B; }
  [StructLayout(LayoutKind.Sequential)] public struct POINT { public int X, Y; }
  [StructLayout(LayoutKind.Sequential)] struct LASTINPUTINFO { public uint cbSize; public uint dwTime; }
  [StructLayout(LayoutKind.Sequential)] struct MOUSEINPUT { public int dx, dy; public uint mouseData, dwFlags, time; public IntPtr extra; }
  [StructLayout(LayoutKind.Sequential)] struct KEYBDINPUT { public ushort wVk, wScan; public uint dwFlags, time; public IntPtr extra; }
  [StructLayout(LayoutKind.Explicit)] struct INPUTU { [FieldOffset(0)] public MOUSEINPUT mi; [FieldOffset(0)] public KEYBDINPUT ki; }
  [StructLayout(LayoutKind.Sequential)] struct INPUT { public uint type; public INPUTU u; }
  [StructLayout(LayoutKind.Sequential)] struct NOTIFYICONIDENTIFIER { public uint cbSize; public IntPtr hWnd; public uint uID; public Guid guidItem; }

  delegate bool EnumProc(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc f, IntPtr l);
  [DllImport("user32.dll")] static extern bool EnumChildWindows(IntPtr p, EnumProc f, IntPtr l);
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] public static extern bool IsWindowEnabled(IntPtr h);
  [DllImport("user32.dll")] public static extern bool IsIconic(IntPtr h);
  [DllImport("user32.dll")] public static extern bool IsWindow(IntPtr h);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
  [DllImport("user32.dll")] static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] static extern bool BringWindowToTop(IntPtr h);
  [DllImport("user32.dll")] static extern bool ShowWindow(IntPtr h, int cmd);
  [DllImport("user32.dll")] static extern bool AttachThreadInput(uint a, uint b, bool attach);
  [DllImport("kernel32.dll")] static extern uint GetCurrentThreadId();
  [DllImport("user32.dll")] static extern void keybd_event(byte vk, byte scan, uint flags, IntPtr extra);
  [DllImport("user32.dll")] static extern bool SystemParametersInfo(uint action, uint param, IntPtr pv, uint flags);
  [DllImport("user32.dll")] static extern bool AllowSetForegroundWindow(int pid);
  [DllImport("user32.dll")] static extern bool GetLastInputInfo(ref LASTINPUTINFO i);
  [DllImport("kernel32.dll")] static extern ulong GetTickCount64();
  [DllImport("user32.dll", SetLastError = true)] static extern uint SendInput(uint n, INPUT[] inputs, int size);
  [DllImport("user32.dll")] static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] static extern bool GetCursorPos(out POINT p);
  [DllImport("user32.dll")] static extern int GetDlgCtrlID(IntPtr h);
  [DllImport("user32.dll")] static extern IntPtr GetParent(IntPtr h);
  [DllImport("user32.dll")] static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern IntPtr SendMessageTimeout(IntPtr h, uint m, IntPtr w, string l, uint flags, uint timeout, out IntPtr result);
  [DllImport("user32.dll")] static extern IntPtr SendMessageTimeout(IntPtr h, uint m, IntPtr w, IntPtr l, uint flags, uint timeout, out IntPtr result);
  [DllImport("user32.dll")] static extern int GetMenuItemCount(IntPtr m);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetMenuString(IntPtr m, uint item, StringBuilder s, int n, uint flags);
  [DllImport("user32.dll")] static extern uint GetMenuState(IntPtr m, uint item, uint flags);
  [DllImport("user32.dll")] static extern bool GetMenuItemRect(IntPtr h, IntPtr m, uint item, out RECT r);
  [DllImport("shell32.dll")] static extern int Shell_NotifyIconGetRect(ref NOTIFYICONIDENTIFIER id, out RECT r);
  [DllImport("kernel32.dll")] public static extern uint WTSGetActiveConsoleSessionId();
  [DllImport("kernel32.dll")] static extern bool ProcessIdToSessionId(uint pid, out uint sid);
  [DllImport("kernel32.dll")] static extern uint GetCurrentProcessId();

  public static string Text(IntPtr h) { var s = new StringBuilder(1024); GetWindowText(h, s, 1024); return s.ToString(); }
  public static string Class(IntPtr h) { var s = new StringBuilder(256); GetClassName(h, s, 256); return s.ToString(); }
  public static int Pid(IntPtr h) { uint p; GetWindowThreadProcessId(h, out p); return (int)p; }
  public static int[] Rect(IntPtr h) { RECT r; GetWindowRect(h, out r); return new int[] { r.L, r.T, r.R, r.B }; }

  // Top-level windows: "hwnd|pid|class|visible|iconic|title". pid 0 = every process.
  public static List<string> Windows(int pid) {
    var o = new List<string>();
    EnumWindows((h, l) => {
      int p = Pid(h);
      if (pid == 0 || p == pid) o.Add(h.ToInt64() + "|" + p + "|" + Class(h) + "|" + (IsWindowVisible(h) ? 1 : 0) + "|" + (IsIconic(h) ? 1 : 0) + "|" + Text(h).Replace("|", "/"));
      return true;
    }, IntPtr.Zero);
    return o;
  }

  // Child windows: "hwnd|class|enabled|visible|text".
  public static List<string> Children(long parent) {
    var o = new List<string>();
    EnumChildWindows(new IntPtr(parent), (h, l) => {
      o.Add(h.ToInt64() + "|" + Class(h) + "|" + (IsWindowEnabled(h) ? 1 : 0) + "|" + (IsWindowVisible(h) ? 1 : 0) + "|" + Text(h).Replace("|", "/"));
      return true;
    }, IntPtr.Zero);
    return o;
  }

  public static string Foreground() {
    IntPtr h = GetForegroundWindow();
    if (h == IntPtr.Zero) return "0|0||";
    return h.ToInt64() + "|" + Pid(h) + "|" + Class(h) + "|" + Text(h).Replace("|", "/");
  }

  static bool tried;
  // Front brings a window to the front the way a click would: plain SetForegroundWindow first, then with
  // the foreground lock relaxed (attached input, a tap of Alt).
  public static bool Front(long hw) {
    IntPtr h = new IntPtr(hw);
    if (!tried) { tried = true; SystemParametersInfo(0x2001 /*SPI_SETFOREGROUNDLOCKTIMEOUT*/, 0, IntPtr.Zero, 2); AllowSetForegroundWindow(-1); }
    if (IsIconic(h)) ShowWindow(h, 9 /*SW_RESTORE*/);
    for (int i = 0; i < 4; i++) {
      if (GetForegroundWindow() == h) return true;
      IntPtr fg = GetForegroundWindow();
      uint dummy;
      uint ft = fg == IntPtr.Zero ? 0 : GetWindowThreadProcessId(fg, out dummy);
      uint me = GetCurrentThreadId();
      if (i >= 1 && ft != 0 && ft != me) AttachThreadInput(me, ft, true);
      if (i >= 2) { keybd_event(0x12, 0, 0, IntPtr.Zero); keybd_event(0x12, 0, 2, IntPtr.Zero); }
      ShowWindow(h, 5 /*SW_SHOW*/);
      BringWindowToTop(h);
      SetForegroundWindow(h);
      if (i >= 1 && ft != 0 && ft != me) AttachThreadInput(me, ft, false);
      System.Threading.Thread.Sleep(150);
    }
    return GetForegroundWindow() == h;
  }

  public static void Minimize(long h) { ShowWindow(new IntPtr(h), 6); }
  public static bool Iconic(long h) { return IsIconic(new IntPtr(h)); }
  public static bool Alive(long h) { return IsWindow(new IntPtr(h)) && IsWindowVisible(new IntPtr(h)); }
  public static int[] RectOf(long h) { return Rect(new IntPtr(h)); }

  public static long IdleMs() {
    var i = new LASTINPUTINFO(); i.cbSize = (uint)Marshal.SizeOf(typeof(LASTINPUTINFO));
    if (!GetLastInputInfo(ref i)) return -1;
    return (long)((uint)GetTickCount64() - i.dwTime);
  }

  static INPUT Mouse(int dx, int dy, uint flags) {
    var x = new INPUT(); x.type = 0; x.u.mi.dx = dx; x.u.mi.dy = dy; x.u.mi.dwFlags = flags; return x;
  }
  // Jiggle: a one-pixel mouse move there and back. Returns how many inputs Windows took (2 = fine).
  public static uint Jiggle() {
    var a = new INPUT[] { Mouse(1, 0, 1), Mouse(-1, 0, 1) };
    return SendInput(2, a, Marshal.SizeOf(typeof(INPUT)));
  }
  // Click at a screen point with the real mouse (right = right button).
  public static uint ClickAt(int x, int y, bool right) {
    SetCursorPos(x, y);
    System.Threading.Thread.Sleep(80);
    uint down = right ? 0x0008u : 0x0002u, up = right ? 0x0010u : 0x0004u;
    var a = new INPUT[] { Mouse(0, 0, down), Mouse(0, 0, up) };
    return SendInput(2, a, Marshal.SizeOf(typeof(INPUT)));
  }
  public static void MoveTo(int x, int y) { SetCursorPos(x, y); }
  public static uint Key(ushort vk) {
    var a = new INPUT[2];
    a[0].type = 1; a[0].u.ki.wVk = vk;
    a[1].type = 1; a[1].u.ki.wVk = vk; a[1].u.ki.dwFlags = 2;
    return SendInput(2, a, Marshal.SizeOf(typeof(INPUT)));
  }

  // Press a push button the way its parent sees a click (WM_COMMAND BN_CLICKED), only when it is enabled.
  public static bool Press(long button) {
    IntPtr b = new IntPtr(button);
    if (!IsWindowEnabled(b) || !IsWindowVisible(b)) return false;
    IntPtr p = GetParent(b);
    int id = GetDlgCtrlID(b);
    return PostMessage(p, 0x0111 /*WM_COMMAND*/, new IntPtr(id & 0xFFFF), b);
  }
  // BM_CLICK: the button's own click (does nothing on a disabled button).
  public static void ButtonClick(long button) {
    IntPtr r;
    SendMessageTimeout(new IntPtr(button), 0x00F5 /*BM_CLICK*/, IntPtr.Zero, IntPtr.Zero, 2, 3000, out r);
  }
  public static void SetText(long h, string text) {
    IntPtr r;
    SendMessageTimeout(new IntPtr(h), 0x000C /*WM_SETTEXT*/, IntPtr.Zero, text, 2, 3000, out r);
  }
  public static void PostMsg(long h, uint msg, long w, long l) { PostMessage(new IntPtr(h), msg, new IntPtr(w), new IntPtr(l)); }

  // Where the tray icon (hwnd, id) is on the screen, or null when the shell doesn't show it.
  public static int[] TrayRect(long hwnd, uint id) {
    var n = new NOTIFYICONIDENTIFIER(); n.cbSize = (uint)Marshal.SizeOf(typeof(NOTIFYICONIDENTIFIER)); n.hWnd = new IntPtr(hwnd); n.uID = id;
    RECT r;
    int hr = Shell_NotifyIconGetRect(ref n, out r);
    if (hr != 0) return null;
    return new int[] { r.L, r.T, r.R, r.B };
  }

  // The items of an open popup menu window (#32768): "index|state|left,top,right,bottom|text".
  public static List<string> MenuItems(long menuWindow) {
    var o = new List<string>();
    IntPtr r;
    SendMessageTimeout(new IntPtr(menuWindow), 0x01E1 /*MN_GETHMENU*/, IntPtr.Zero, IntPtr.Zero, 2, 2000, out r);
    if (r == IntPtr.Zero) return o;
    int n = GetMenuItemCount(r);
    for (int i = 0; i < n; i++) {
      var s = new StringBuilder(256);
      GetMenuString(r, (uint)i, s, 256, 0x400 /*MF_BYPOSITION*/);
      uint st = GetMenuState(r, (uint)i, 0x400);
      RECT rc; GetMenuItemRect(IntPtr.Zero, r, (uint)i, out rc);
      o.Add(i + "|" + st + "|" + rc.L + "," + rc.T + "," + rc.R + "," + rc.B + "|" + s.ToString());
    }
    return o;
  }

  public static uint MySession() { uint s; ProcessIdToSessionId(GetCurrentProcessId(), out s); return s; }
}
