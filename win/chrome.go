//go:build windows

package win

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

// ChromePath finds chrome.exe, or returns "".
func ChromePath() string {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\chrome.exe`, registry.QUERY_VALUE)
		if err == nil {
			v, _, err := k.GetStringValue("")
			k.Close()
			if err == nil && v != "" {
				if _, err := os.Stat(v); err == nil {
					return v
				}
			}
		}
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
		p := filepath.Join(os.Getenv(env), "Google", "Chrome", "Application", "chrome.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// OpenApp opens a page of Study Guard in its own Chrome window, or the default browser when Chrome isn't found.
func OpenApp(url string) {
	if c := ChromePath(); c != "" {
		cmd := exec.Command(c, "--app="+url, "--window-size=1100,800")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: false}
		if cmd.Start() == nil {
			go cmd.Wait()
			return
		}
	}
	Open(url)
}

// ChromePolicy reads a number from Chrome's machine policies (-1 when it isn't set).
func ChromePolicy(name string) int {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Policies\Google\Chrome`, registry.QUERY_VALUE)
	if err != nil {
		return -1
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	if err != nil {
		return -1
	}
	return int(v)
}
