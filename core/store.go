package core

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FileStore keeps state and days as JSON files under Dir.
//
//	Dir/state.json (+ state.json.bak)  current state
//	Dir/days/2026-12-15.json           finished days
//	AliveDir/20261215.log              heartbeats from the watchdog service, one unix second per line
type FileStore struct {
	Dir      string
	AliveDir string
	mu       sync.Mutex
}

var dayRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// writeAtomic writes through a temp file and rename, keeping the previous copy as .bak.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if _, err := os.Stat(path); err == nil {
		_ = copyFile(path, path+".bak")
	}
	return os.Rename(tmp, path)
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	// only keep a backup that is valid JSON
	if !json.Valid(b) {
		return errors.New("not json")
	}
	return os.WriteFile(dst, b, 0o644)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// SaveState writes the state.
func (fs *FileStore) SaveState(s State) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(fs.Dir, "state.json"), b)
}

// LoadState reads the state, falling back to the backup copy. ok is false when there is none.
func (fs *FileStore) LoadState() (*State, bool) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	for _, p := range []string{"state.json", "state.json.bak"} {
		var s State
		if err := readJSON(filepath.Join(fs.Dir, p), &s); err == nil && dayRe.MatchString(s.Day.Day) {
			s.Day.Fix()
			s.Settings.Active = s.Settings.Active.Normalize()
			if s.Settings.Pending != nil {
				p := s.Settings.Pending.Normalize()
				s.Settings.Pending = &p
			}
			if !dayRe.MatchString(s.InstallDay) {
				s.InstallDay = s.Day.Day
			}
			return &s, true
		}
	}
	return nil, false
}

// SaveDay writes a finished day.
func (fs *FileStore) SaveDay(d DayState) error {
	if !dayRe.MatchString(d.Day) {
		return errors.New("bad day")
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(fs.Dir, "days", d.Day+".json"), b)
}

// LoadDay reads a finished day.
func (fs *FileStore) LoadDay(day string) (DayState, bool) {
	if !dayRe.MatchString(day) {
		return DayState{}, false
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	for _, p := range []string{day + ".json", day + ".json.bak"} {
		var d DayState
		if err := readJSON(filepath.Join(fs.Dir, "days", p), &d); err == nil && d.Day == day {
			d.Fix()
			return d, true
		}
	}
	return DayState{}, false
}

// Days lists saved day keys, oldest first.
func (fs *FileStore) Days() []string {
	ents, _ := os.ReadDir(filepath.Join(fs.Dir, "days"))
	var out []string
	for _, e := range ents {
		n := strings.TrimSuffix(e.Name(), ".json")
		if dayRe.MatchString(n) && strings.HasSuffix(e.Name(), ".json") {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// Heartbeats reads the watchdog's heartbeat files for (from, to], oldest first. A second written twice counts once.
func (fs *FileStore) Heartbeats(from, to time.Time) []Heartbeat {
	if fs.AliveDir == "" || !to.After(from) {
		return nil
	}
	if to.Sub(from) > 14*24*time.Hour {
		from = to.Add(-14 * 24 * time.Hour)
	}
	var out []Heartbeat
	seen := map[int64]bool{}
	for d := from.UTC().Truncate(24 * time.Hour); !d.After(to.UTC()); d = d.Add(24 * time.Hour) {
		f, err := os.Open(filepath.Join(fs.AliveDir, d.Format("20060102")+".log"))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			h, ok := ParseHeartbeat(sc.Text())
			if !ok || seen[h.T.Unix()] {
				continue
			}
			if h.T.After(from) && !h.T.After(to) {
				seen[h.T.Unix()] = true
				out = append(out, h)
			}
		}
		f.Close()
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T.Before(out[j].T) })
	return out
}

// AppendHeartbeat writes an old-format line (the time only). Such lines count as untracked in a gap.
// Deprecated: the watchdog writes AppendHeartbeatV2.
func AppendHeartbeat(dir string, t time.Time) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, t.UTC().Format("20060102")+".log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(strconv.FormatInt(t.Unix(), 10) + "\n")
	return err
}

// PruneHeartbeats removes heartbeat files older than keep days.
func PruneHeartbeats(dir string, now time.Time, keep int) {
	ents, _ := os.ReadDir(dir)
	cut := now.UTC().AddDate(0, 0, -keep).Format("20060102")
	for _, e := range ents {
		n := strings.TrimSuffix(e.Name(), ".log")
		if len(n) == 8 && n < cut {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// InstalledAt reads when the watchdog service first ran on this laptop (the file only it can write).
func InstalledAt(aliveDir string) (time.Time, bool) {
	b, err := os.ReadFile(filepath.Join(aliveDir, "installed"))
	if err != nil {
		return time.Time{}, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}, false
	}
	return time.Unix(n, 0), true
}

// MarkInstalled writes that time once.
func MarkInstalled(aliveDir string, t time.Time) error {
	name := filepath.Join(aliveDir, "installed")
	if _, err := os.Stat(name); err == nil {
		return nil
	}
	if err := os.MkdirAll(aliveDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(name, []byte(strconv.FormatInt(t.Unix(), 10)+"\n"), 0o644)
}
