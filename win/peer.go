package win

// This file has no build tag: the decision is plain Go and tested on any OS; Lookup is PortOwnerExe on Windows.

import (
	"log"
	"strings"
	"sync"
	"time"
)

// PeerCheck decides whether a local connection to Study Guard's server comes from Chrome: the program
// that owns the other end of the TCP connection must be chrome.exe. Any error while finding out allows
// the request (fail open, logged once), so a Windows quirk can never cut the extension off.
type PeerCheck struct {
	// Lookup returns the program path owning the connection (own port, other port): PortOwnerExe.
	Lookup func(localPort, remotePort uint16) (string, error)
	// ServerPort is the port Study Guard's server listens on.
	ServerPort func() int
	Log        *log.Logger
	// Now is the clock for the cache (time.Now when nil).
	Now func() time.Time

	mu       sync.Mutex
	cache    map[uint16]peerVerdict
	loggedEr bool
	refused  map[string]bool
}

type peerVerdict struct {
	ok bool
	at time.Time
}

// peerCacheFor: a browser keeps its connection open, so one look per connection is enough. Kept short so
// a port reused by another program is looked at again soon.
const peerCacheFor = 10 * time.Second

// Allow reports whether the request from remoteAddr ("127.0.0.1:52344") may go on.
func (c *PeerCheck) Allow(remoteAddr string) bool {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	port, err := SplitLoopback(remoteAddr)
	if err != nil {
		return c.failOpen("caller address", err)
	}
	sp := 0
	if c.ServerPort != nil {
		sp = c.ServerPort()
	}
	if sp <= 0 || sp > 65535 || c.Lookup == nil {
		return c.failOpen("server port", nil)
	}
	t := now()
	c.mu.Lock()
	if v, ok := c.cache[port]; ok && t.Sub(v.at) < peerCacheFor && !t.Before(v.at) {
		c.mu.Unlock()
		return v.ok
	}
	c.mu.Unlock()
	path, err := c.Lookup(port, uint16(sp))
	if err != nil {
		return c.failOpen("caller program", err)
	}
	exe := baseName(path)
	ok := exe == "chrome.exe"
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cache == nil || len(c.cache) > 256 {
		c.cache = map[uint16]peerVerdict{}
	}
	c.cache[port] = peerVerdict{ok: ok, at: t}
	if !ok {
		if c.refused == nil {
			c.refused = map[string]bool{}
		}
		if !c.refused[exe] && len(c.refused) < 50 {
			c.refused[exe] = true
			c.logf("refused a browser report from %s (only chrome.exe may send them)", path)
		}
	}
	return ok
}

func (c *PeerCheck) failOpen(what string, err error) bool {
	c.mu.Lock()
	first := !c.loggedEr
	c.loggedEr = true
	c.mu.Unlock()
	if first {
		c.logf("couldn't check the %s of a browser report (%v): allowing it; later failures aren't logged", what, err)
	}
	return true
}

func (c *PeerCheck) logf(f string, args ...any) {
	if c.Log != nil {
		c.Log.Printf(f, args...)
	}
}

// baseName is the lower-case file name of a Windows or slash path.
func baseName(p string) string {
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		p = p[i+1:]
	}
	return strings.ToLower(p)
}
