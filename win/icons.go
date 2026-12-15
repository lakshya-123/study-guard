//go:build windows

package win

import (
	"embed"
	"strings"
)

//go:embed icons/app.ico
var iconFS embed.FS

// Icons returns the embedded icons by name ("app": the program icon). Tray icons are drawn in tile.go.
func Icons() map[string][]byte {
	out := map[string][]byte{}
	ents, _ := iconFS.ReadDir("icons")
	for _, e := range ents {
		b, err := iconFS.ReadFile("icons/" + e.Name())
		if err == nil {
			out[strings.TrimSuffix(e.Name(), ".ico")] = b
		}
	}
	return out
}
