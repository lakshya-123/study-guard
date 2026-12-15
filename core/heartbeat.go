package core

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Heartbeat is one line the watchdog service writes every HeartbeatEvery, in alive/YYYYMMDD.log (UTC date):
//
//	<unix> <agent> <offSec> <day>
//
// Old (1.0) lines hold only <unix>; they parse with Agent "" (unknown), OffSec -1 and Day "".
type Heartbeat struct {
	T      time.Time
	Agent  string // HBUp, HBHung, HBDown, HBNone, or "" for an old line
	OffSec int    // off-task plus charged untracked seconds today, as the agent last reported them; -1 if unknown
	Day    string // the agent's study day (YYYY-MM-DD) that OffSec belongs to; "" if unknown
}

// What the watchdog saw of the agent when it wrote a heartbeat.
const (
	HBUp   = "up"   // the agent is running in the console session (and answering)
	HBHung = "hung" // the agent is running but hasn't answered for a while
	HBDown = "down" // the session is usable but the agent isn't running: counted as untracked
	HBNone = "none" // no usable session (locked, signed out, sign-in screen): not counted
)

// HeartbeatSource returns the watchdog service's heartbeats with times in (from, to], oldest first.
type HeartbeatSource func(from, to time.Time) []Heartbeat

// Line formats a heartbeat as the watchdog writes it (without the newline).
func (h Heartbeat) Line() string {
	agent := h.Agent
	switch agent {
	case HBUp, HBHung, HBDown, HBNone:
	default:
		agent = HBNone
	}
	off := h.OffSec
	if off < 0 {
		off = -1
	}
	day := h.Day
	if !dayRe.MatchString(day) {
		day = "-"
	}
	return strconv.FormatInt(h.T.Unix(), 10) + " " + agent + " " + strconv.Itoa(off) + " " + day
}

// ParseHeartbeat reads one line, old or new format.
func ParseHeartbeat(line string) (Heartbeat, bool) {
	f := strings.Fields(line)
	if len(f) == 0 {
		return Heartbeat{}, false
	}
	n, err := strconv.ParseInt(f[0], 10, 64)
	if err != nil || n <= 0 {
		return Heartbeat{}, false
	}
	h := Heartbeat{T: time.Unix(n, 0), OffSec: -1}
	if len(f) > 1 {
		switch f[1] {
		case HBUp, HBHung, HBDown, HBNone:
			h.Agent = f[1]
		default:
			h.Agent = "" // unknown flag: treat like an old line
		}
	}
	if len(f) > 2 {
		if v, err := strconv.Atoi(f[2]); err == nil && v >= 0 && v <= 48*3600 {
			h.OffSec = v
		}
	}
	if len(f) > 3 && dayRe.MatchString(f[3]) {
		h.Day = f[3]
	}
	return h, true
}

// AppendHeartbeatV2 is what the watchdog service writes every 10 seconds. Files are named by UTC date.
func AppendHeartbeatV2(dir string, hb Heartbeat) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, hb.T.UTC().Format("20060102")+".log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(hb.Line() + "\n")
	return err
}
