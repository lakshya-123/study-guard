package agent

import (
	"encoding/json"
	"os"
	"sort"
	"strings"

	"studyguard/core"
)

// Sound sessions this agent muted are written to MutedFile as they change. If Study Guard is killed or
// crashes while blocking, the next start gives that sound back (by session, and by program in case the
// session was restarted), so nothing stays muted for good.

type mutedEntry struct {
	Key string `json:"key"`
	Exe string `json:"exe,omitempty"`
}

// applyMute carries out the engine's mute and unmute requests and keeps the record of what is muted.
func (a *Agent) applyMute(act core.Action, audio []core.AudioProc) {
	if len(act.Mute) == 0 && len(act.Unmute) == 0 {
		return
	}
	exeOf := map[string]string{}
	for _, p := range audio {
		exeOf[p.Key] = strings.ToLower(p.Exe)
	}
	for _, k := range act.Mute {
		a.mutedSet[k] = exeOf[k]
	}
	for _, k := range act.Unmute {
		delete(a.mutedSet, k)
	}
	// Write the record before muting, so a kill in between can't leave a mute nobody knows about.
	a.writeMuted()
	for _, k := range act.Mute {
		a.P.SetMute(k, true)
	}
	for _, k := range act.Unmute {
		a.P.SetMute(k, false)
	}
	if len(act.Mute) > 0 {
		a.Log.Printf("muted %d sound session(s) from off-task programs", len(act.Mute))
	}
}

// unmuteAll gives back every sound this agent muted (on hand-over and on exit).
func (a *Agent) unmuteAll() {
	if len(a.mutedSet) == 0 {
		return
	}
	for k := range a.mutedSet {
		a.P.SetMute(k, false)
	}
	a.Log.Printf("gave back %d muted sound session(s)", len(a.mutedSet))
	a.mutedSet = map[string]string{}
	a.P.SyncSound()
	a.writeMuted()
}

// restoreSound runs once at start: anything a previous run muted and never gave back is unmuted.
func (a *Agent) restoreSound() {
	b, err := os.ReadFile(a.MutedFile)
	if err != nil {
		return
	}
	var left []mutedEntry
	if json.Unmarshal(b, &left) != nil || len(left) == 0 {
		return
	}
	exes := map[string]bool{}
	for _, m := range left {
		a.P.SetMute(m.Key, false)
		if m.Exe != "" {
			exes[m.Exe] = true
		}
	}
	for x := range exes {
		a.P.UnmuteProgram(x)
	}
	a.Log.Printf("gave back %d sound session(s) a previous run left muted", len(left))
	a.writeMuted()
}

func (a *Agent) writeMuted() {
	list := make([]mutedEntry, 0, len(a.mutedSet))
	for k, x := range a.mutedSet {
		list = append(list, mutedEntry{Key: k, Exe: x})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Key < list[j].Key })
	if len(list) == 0 {
		if err := os.Remove(a.MutedFile); err != nil && !os.IsNotExist(err) {
			a.Log.Printf("couldn't clear the muted-sound record: %v", err)
		}
		return
	}
	b, _ := json.Marshal(list)
	tmp := a.MutedFile + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		a.Log.Printf("couldn't save the muted-sound record: %v", err)
		return
	}
	if err := os.Rename(tmp, a.MutedFile); err != nil {
		a.Log.Printf("couldn't save the muted-sound record: %v", err)
	}
}
