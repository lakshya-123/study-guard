package core

import "time"

// Bucket is where a second of laptop time lands.
type Bucket string

const (
	BStudy     Bucket = "study"
	BEssential Bucket = "essential"
	BOffTask   Bucket = "offtask"
	BAway      Bucket = "away"
	BUntracked Bucket = "untracked"
	BOff       Bucket = "off" // locked or asleep: not counted anywhere
)

// Segment is a stretch of time with one bucket and label, for the timeline and the accuracy check.
type Segment struct {
	Start   time.Time `json:"s"`
	End     time.Time `json:"e"`
	Bucket  Bucket    `json:"b"`
	Label   string    `json:"l,omitempty"`
	Subject string    `json:"sub,omitempty"`
	Why     string    `json:"w,omitempty"`
	Self    bool      `json:"self,omitempty"` // self-reported study
	// Display is Label as shown (DisplayLabel: "VLC media player" for "vlc"). Filled only in what the API
	// hands out (the snapshot's timeline, /api/day); never saved.
	Display string `json:"display,omitempty"`
	// Ms is the time counted in this stretch. It can be less than End-Start (seconds asleep or locked
	// inside a stretch aren't counted). Summed, it equals the day's totals exactly. 0 in older records.
	Ms int64 `json:"ms,omitempty"`
}

// ItemKey names one app, site or file in DayState.Items: "bucket|kind|name".
func ItemKey(b Bucket, kind, name string) string { return string(b) + "|" + kind + "|" + name }

// TitleLog keeps chat titles for rules that log titles (Gemini).
type TitleLog struct {
	Label string `json:"l"`
	Title string `json:"t"`
	Ms    int64  `json:"ms"`
}

// DayState is one study day's record.
type DayState struct {
	Day          string           `json:"day"`
	Ms           map[Bucket]int64 `json:"ms"`
	SubjectMs    map[string]int64 `json:"subjectMs"`
	RuleMs       map[string]int64 `json:"ruleMs"`
	StudyTop     map[string]int64 `json:"studyTop"`
	OffTop       map[string]int64 `json:"offTop"`
	SelfMs       int64            `json:"selfMs"`
	PassesUsed   int              `json:"passesUsed"`
	Reasons      map[string]int   `json:"reasons"`
	Segments     []Segment        `json:"segments"`
	Titles       []TitleLog       `json:"titles"`
	ClockChanges int              `json:"clockChanges"`
	Flags        map[string]bool  `json:"flags"` // one-time notices already shown
	Events       []string         `json:"events"`
	GoalMin      int              `json:"goalMin"`
	LimitMin     int              `json:"limitMin"`
	// FaultMs is time Study Guard itself lost (a stall, a crash, a hang) that is not counted anywhere,
	// up to FaultAllowance a day. Beyond that, such time is untracked as before.
	FaultMs int64 `json:"faultMs,omitempty"`
	// Items is time per app, site or file and bucket, keyed by ItemKey, for the day review.
	Items map[string]int64 `json:"items,omitempty"`
	// ItemWhy is the engine's reason for each item in Items, as last booked (the same key), so Review your
	// day gives the same reason as the Record.
	ItemWhy map[string]string `json:"itemWhy,omitempty"`
	// Marked lists the sites and apps he marked "This is study" today (at most MaxMarksPerDay).
	Marked []string `json:"marked,omitempty"`
	// Names gives the shown name of each label in StudyTop and OffTop ("vlc" -> "VLC media player"). Filled
	// only by PastDay for the API; never saved.
	Names map[string]string `json:"names,omitempty"`
}

// NewDay makes an empty day.
func NewDay(day string) DayState {
	return DayState{Day: day, Ms: map[Bucket]int64{}, SubjectMs: map[string]int64{}, RuleMs: map[string]int64{},
		StudyTop: map[string]int64{}, OffTop: map[string]int64{}, Reasons: map[string]int{}, Flags: map[string]bool{},
		Segments: []Segment{}, Titles: []TitleLog{}, Events: []string{}, Items: map[string]int64{}, ItemWhy: map[string]string{}, Marked: []string{}}
}

// Fix fills nil maps after loading an older or damaged file.
func (d *DayState) Fix() {
	if d.Ms == nil {
		d.Ms = map[Bucket]int64{}
	}
	if d.SubjectMs == nil {
		d.SubjectMs = map[string]int64{}
	}
	if d.RuleMs == nil {
		d.RuleMs = map[string]int64{}
	}
	if d.StudyTop == nil {
		d.StudyTop = map[string]int64{}
	}
	if d.OffTop == nil {
		d.OffTop = map[string]int64{}
	}
	if d.Reasons == nil {
		d.Reasons = map[string]int{}
	}
	if d.Flags == nil {
		d.Flags = map[string]bool{}
	}
	if d.Segments == nil {
		d.Segments = []Segment{}
	}
	if d.Titles == nil {
		d.Titles = []TitleLog{}
	}
	if d.Events == nil {
		d.Events = []string{}
	}
	if d.Items == nil {
		d.Items = map[string]int64{}
	}
	if d.ItemWhy == nil {
		d.ItemWhy = map[string]string{}
	}
	if d.Marked == nil {
		d.Marked = []string{}
	}
}

// OffUsedMs: off-task plus untracked time, which both count against the limit.
func (d DayState) OffUsedMs() int64 { return d.Ms[BOffTask] + d.Ms[BUntracked] }

// Offline is the book-and-notebook timer.
type Offline struct {
	Active    bool      `json:"active"`
	Paused    bool      `json:"paused"`
	Subject   string    `json:"subject"`
	Started   time.Time `json:"started"`
	NextCheck time.Time `json:"nextCheck"`
	// CheckShown: the notice for the current check was already sent.
	CheckShown bool `json:"checkShown,omitempty"`
	// CountedMs: offline study counted since Started (time paused or waiting for the check not included).
	CountedMs int64 `json:"countedMs,omitempty"`
}

// StateVersion is the version of the saved state this build writes. Older states are migrated once on load.
const StateVersion = 2

// State is everything saved between runs.
type State struct {
	Version      int           `json:"version"`
	InstallDay   string        `json:"installDay"`
	EnforceEarly bool          `json:"enforceEarly"` // "start blocking now" on the watch-only day
	LastTrusted  time.Time     `json:"lastTrusted"`
	Settings     SettingsState `json:"settings"`
	Day          DayState      `json:"day"`
	FocusUntil   time.Time     `json:"focusUntil"`
	FocusLen     int           `json:"focusLen"` // minutes, as started
	PassUntil    time.Time     `json:"passUntil"`
	PassLen      int           `json:"passLen"`
	PassAsked    time.Time     `json:"passAsked"`
	Offline      Offline       `json:"offline"`
	LastStudyURL string        `json:"lastStudyUrl"`
	// LastStudyTitle is that page's title, for "Back to <title>".
	LastStudyTitle string `json:"lastStudyTitle,omitempty"`

	// InstalledAt is when counting first started. The watch-only first day ends at the first day start
	// at least 20 hours later. Zero means "set it on the first tick".
	InstalledAt time.Time `json:"installedAt"`

	// Clock anchor (A3): the boot the last tick ran in, the time since boot at that tick, and the clock
	// offset in force then. On a restart in the same boot, trusted time = LastTrusted + elapsed boot time.
	ClockBoot     string `json:"clockBoot,omitempty"`
	ClockTickMs   int64  `json:"clockTickMs,omitempty"`
	ClockOffsetMs int64  `json:"clockOffsetMs,omitempty"`

	// The time zone (seconds east of UTC) frozen for study day ZoneDay: a zone change waits until the next day.
	ZoneDay    string `json:"zoneDay,omitempty"`
	ZoneOffset int    `json:"zoneOffset,omitempty"`
}

// NewState for a first run on `day`.
func NewState(day string) *State {
	return &State{Version: StateVersion, InstallDay: day, Settings: SettingsState{Active: DefaultSettings()}, Day: NewDay(day)}
}

// Clone copies a day so it can be read while counting goes on.
func (d DayState) Clone() DayState {
	c := d
	c.Ms = map[Bucket]int64{}
	for k, v := range d.Ms {
		c.Ms[k] = v
	}
	cp := func(m map[string]int64) map[string]int64 {
		out := make(map[string]int64, len(m))
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	c.SubjectMs, c.RuleMs, c.StudyTop, c.OffTop = cp(d.SubjectMs), cp(d.RuleMs), cp(d.StudyTop), cp(d.OffTop)
	c.Reasons = make(map[string]int, len(d.Reasons))
	for k, v := range d.Reasons {
		c.Reasons[k] = v
	}
	c.Flags = make(map[string]bool, len(d.Flags))
	for k, v := range d.Flags {
		c.Flags[k] = v
	}
	c.Items = cp(d.Items)
	c.Marked = append([]string(nil), d.Marked...)
	c.Segments = append([]Segment(nil), d.Segments...)
	c.Titles = append([]TitleLog(nil), d.Titles...)
	c.Events = append([]string(nil), d.Events...)
	return c
}
