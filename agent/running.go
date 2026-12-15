package agent

import (
	"fmt"
	"time"
)

// FindRunning looks for the Study Guard already running in Windows session sid: it asks each local port's
// /api/info and returns that copy's page address ("http://127.0.0.1:47615/"), or "" when none answers for
// this session. A copy that is still starting may not listen yet, so it asks up to `tries` times, `wait`
// apart (sleep is time.Sleep outside tests).
func FindRunning(sid uint32, ports []int, get func(url string) (map[string]any, error), tries int, wait time.Duration, sleep func(time.Duration)) string {
	for t := 0; t < tries; t++ {
		if t > 0 {
			sleep(wait)
		}
		for _, port := range ports {
			info, err := get(fmt.Sprintf("http://127.0.0.1:%d/api/info", port))
			if err != nil || info == nil {
				continue
			}
			if s, ok := info["session"].(float64); ok && s >= 0 && uint32(s) == sid {
				return fmt.Sprintf("http://127.0.0.1:%d/", port)
			}
		}
	}
	return ""
}
