package win

import (
	"bytes"
	"errors"
	"log"
	"strings"
	"testing"
	"time"
)

func TestPeerCheck(t *testing.T) {
	var buf bytes.Buffer
	owners := map[[2]uint16]string{
		{52344, 47615}: `C:\Program Files\Google\Chrome\Application\chrome.exe`,
		{52345, 47615}: `C:\Users\me\AppData\Local\Programs\Python\Python312\python.exe`,
		{52346, 47615}: `C:\Program Files\Google\Chrome\Application\CHROME.EXE`,
	}
	looks := 0
	clock := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	c := &PeerCheck{
		Lookup: func(l, r uint16) (string, error) {
			looks++
			if p, ok := owners[[2]uint16{l, r}]; ok {
				return p, nil
			}
			return "", ErrNoConn
		},
		ServerPort: func() int { return 47615 },
		Log:        log.New(&buf, "", 0),
		Now:        func() time.Time { return clock },
	}
	if !c.Allow("127.0.0.1:52344") {
		t.Fatal("chrome refused")
	}
	if !c.Allow("127.0.0.1:52346") {
		t.Fatal("CHROME.EXE refused")
	}
	if c.Allow("127.0.0.1:52345") {
		t.Fatal("python allowed")
	}
	if c.Allow("127.0.0.1:52345") || !strings.Contains(buf.String(), "python.exe") || strings.Count(buf.String(), "refused") != 1 {
		t.Fatalf("refusal logged wrong: %q", buf.String())
	}
	// Cached for a while: one lookup per connection.
	n := looks
	c.Allow("127.0.0.1:52344")
	if looks != n {
		t.Fatal("no cache")
	}
	clock = clock.Add(11 * time.Second)
	c.Allow("127.0.0.1:52344")
	if looks != n+1 {
		t.Fatal("cache never expires")
	}
	// Fail open: an unknown connection, a lookup error or an odd address is allowed, logged once.
	buf.Reset()
	if !c.Allow("127.0.0.1:60000") || !c.Allow("[::1]:5000") {
		t.Fatal("not fail-open")
	}
	c.Lookup = func(l, r uint16) (string, error) { return "", errors.New("access denied") }
	if !c.Allow("127.0.0.1:60001") {
		t.Fatal("lookup error refused")
	}
	if strings.Count(buf.String(), "allowing") != 1 {
		t.Fatalf("fail-open logged %d times: %q", strings.Count(buf.String(), "allowing"), buf.String())
	}
	// No server port known yet: allow.
	c2 := &PeerCheck{Lookup: c.Lookup, ServerPort: func() int { return 0 }}
	if !c2.Allow("127.0.0.1:52345") {
		t.Fatal("no server port: refused")
	}
}
