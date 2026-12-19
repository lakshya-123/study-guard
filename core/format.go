package core

import (
	"fmt"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// One format for every clock time and countdown in Go texts (round 3 rule; the web and the extension
// use the same forms).

// ClockSep joins a clock time to its AM or PM: a no-break space (U+00A0), so "9:29 PM" never breaks across
// lines (round 6, every formatter: Go, web and extension).
const ClockSep = "\u00a0"

// FmtClockMin is a minute of the day on the 12-hour clock, without ":00" for whole hours: "4 AM", "9:27 PM".
func FmtClockMin(min int) string {
	min = ((min % (24 * 60)) + 24*60) % (24 * 60)
	return clockStr(min)
}

// FmtClock is a moment as FmtClockMin in loc (nil: local time).
func FmtClock(t time.Time, loc *time.Location) string { return FmtClockMin(MinuteOfDay(t, loc)) }

// FmtCountdown is a running clock, floored to the second, with no leading zero on the minutes (round 4):
// "m:ss" under an hour ("3:01", "37:15", "0:57"), "h:mm:ss" from an hour ("1:05:12"). Negative counts as zero.
func FmtCountdown(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int64(d / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// friendlyNames: common Windows programs by their program file (lower case, without .exe).
var friendlyNames = map[string]string{
	"vlc":                           "VLC media player",
	"calculatorapp":                 "Calculator",
	"calculator":                    "Calculator",
	"calc":                          "Calculator",
	"win32calc":                     "Calculator",
	"notepad":                       "Notepad",
	"notepad++":                     "Notepad++",
	"explorer":                      "File Explorer",
	"msedge":                        "Microsoft Edge",
	"chrome":                        "Google Chrome",
	"firefox":                       "Firefox",
	"brave":                         "Brave",
	"opera":                         "Opera",
	"winword":                       "Word",
	"excel":                         "Excel",
	"powerpnt":                      "PowerPoint",
	"onenote":                       "OneNote",
	"outlook":                       "Outlook",
	"olk":                           "Outlook",
	"acrord32":                      "Adobe Acrobat",
	"acrobat":                       "Adobe Acrobat",
	"sumatrapdf":                    "SumatraPDF",
	"code":                          "Visual Studio Code",
	"devenv":                        "Visual Studio",
	"whatsapp":                      "WhatsApp",
	"whatsapp.root":                 "WhatsApp",
	"telegram":                      "Telegram",
	"spotify":                       "Spotify",
	"zoom":                          "Zoom",
	"ms-teams":                      "Microsoft Teams",
	"teams":                         "Microsoft Teams",
	"steam":                         "Steam",
	"steamwebhelper":                "Steam",
	"discord":                       "Discord",
	"slack":                         "Slack",
	"netflix":                       "Netflix",
	"wmplayer":                      "Windows Media Player",
	"microsoft.media.player":        "Media Player",
	"photos":                        "Photos",
	"microsoft.photos":              "Photos",
	"mspaint":                       "Paint",
	"snippingtool":                  "Snipping Tool",
	"windowsterminal":               "Windows Terminal",
	"cmd":                           "Command Prompt",
	"powershell":                    "PowerShell",
	"pwsh":                          "PowerShell",
	"taskmgr":                       "Task Manager",
	"systemsettings":                "Settings",
	"applicationframehost":          "Windows app",
	"searchhost":                    "Windows Search",
	"startmenuexperiencehost":       "Start menu",
	"shellexperiencehost":           "Windows",
	"lockapp":                       "Lock screen",
	"studyguard":                    "Study Guard",
	"epicgameslauncher":             "Epic Games",
	"riotclientservices":            "Riot Client",
	"minecraft":                     "Minecraft",
	"minecraftlauncher":             "Minecraft",
	"robloxplayerbeta":              "Roblox",
	"potplayermini64":               "PotPlayer",
	"mpc-hc64":                      "MPC-HC",
	"obs64":                         "OBS Studio",
	"anki":                          "Anki",
	"obsidian":                      "Obsidian",
	"notion":                        "Notion",
	"kindle":                        "Kindle",
	"foxitpdfreader":                "Foxit PDF Reader",
	"msaccess":                      "Access",
	"wordpad":                       "WordPad",
	"skype":                         "Skype",
	"microsoft.msn.weather":         "Weather",
	"video.ui":                      "Movies & TV",
	"gamebar":                       "Xbox Game Bar",
	"xboxapp":                       "Xbox",
	"xbox":                          "Xbox",
	"idea64":                        "IntelliJ IDEA",
	"pycharm64":                     "PyCharm",
	"winrar":                        "WinRAR",
	"7zfm":                          "7-Zip",
	"googledrivefs":                 "Google Drive",
	"onedrive":                      "OneDrive",
	"msteams":                       "Microsoft Teams",
	"zoom.us":                       "Zoom",
	"instagram":                     "Instagram",
	"youtube":                       "YouTube",
	"primevideo":                    "Prime Video",
	"hotstar":                       "Disney+ Hotstar",
	"disneyplus":                    "Disney+",
	"jiocinema":                     "JioCinema",
	"mxplayer":                      "MX Player",
	"pdfxedit":                      "PDF-XChange Editor",
	"geogebra":                      "GeoGebra",
	"texstudio":                     "TeXstudio",
	"libreoffice":                   "LibreOffice",
	"soffice":                       "LibreOffice",
	"zotero":                        "Zotero",
	"msedgewebview2":                "Microsoft Edge WebView",
	"microsoftedge":                 "Microsoft Edge",
	"internet explorer":             "Internet Explorer",
	"iexplore":                      "Internet Explorer",
	"chromium":                      "Chromium",
	"vivaldi":                       "Vivaldi",
	"thunderbird":                   "Thunderbird",
	"bittorrent":                    "BitTorrent",
	"qbittorrent":                   "qBittorrent",
	"utorrent":                      "uTorrent",
	"messenger":                     "Messenger",
	"signal":                        "Signal",
	"battle.net":                    "Battle.net",
	"origin":                        "Origin",
	"eadesktop":                     "EA app",
	"ubisoftconnect":                "Ubisoft Connect",
	"gog galaxy":                    "GOG Galaxy",
	"galaxyclient":                  "GOG Galaxy",
	"leagueclient":                  "League of Legends",
	"valorant":                      "Valorant",
	"fortniteclient-win64-shipping": "Fortnite",
}

// DisplayName is the one friendly name of a program for every screen: "vlc.exe" -> "VLC media player",
// "CalculatorApp.exe" -> "Calculator". A program not in the table keeps its file name without ".exe",
// first letter capital ("anydesk.exe" -> "Anydesk"). A full path is cut to its file name. "" stays "".
func DisplayName(exe string) string {
	x := strings.TrimSpace(exe)
	if x == "" {
		return ""
	}
	x = strings.ReplaceAll(x, `\`, "/")
	x = path.Base(x)
	low := strings.ToLower(x)
	if strings.HasSuffix(low, ".exe") {
		x, low = x[:len(x)-4], low[:len(low)-4]
	}
	if n, ok := friendlyNames[low]; ok {
		return n
	}
	if x == "" {
		return strings.TrimSpace(exe)
	}
	r, size := utf8.DecodeRuneInString(x)
	return string(unicode.ToUpper(r)) + x[size:]
}

// isExeName: does a label look like a program file ("vlc.exe"), as opposed to a site or a title?
func isExeName(s string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(s)), ".exe")
}

// DisplayLabel is a record label as shown: a program's label ("vlc", "vlc.exe", "Playing: vlc") gets its
// friendly name ("VLC media player"); sites ("youtube.com"), files ("notes.pdf") and Study Guard's own words
// ("Away", "Empty tab") stay as they are.
func DisplayLabel(label string) string {
	if label == legacyNotTracked {
		return LabelNotTracked // records saved before round 4
	}
	if rest, ok := strings.CutPrefix(label, "Playing: "); ok {
		return "Playing: " + DisplayLabel(rest)
	}
	l := strings.TrimSpace(label)
	if l == "" {
		return label
	}
	if isExeName(l) {
		return DisplayName(l)
	}
	if strings.ContainsAny(l, ". :/\\") || strings.ToLower(l) != l {
		return label // a site, a file, a title or a label Study Guard wrote itself
	}
	return DisplayName(l)
}
