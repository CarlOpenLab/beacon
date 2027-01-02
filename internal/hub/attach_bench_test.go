package hub

import (
	"testing"
	"time"

	"github.com/CarlOpenLab/beacon/internal/protocol"
)

// BenchmarkAttachReplayParallel measures clients attaching to a session whose
// ring is full and replaying it over a deflate-capable transport. Attach used
// to read and compress the whole ring under the hub's lock, so every other
// client of every session waited on it; preparation now happens outside the
// lock, as flush already did.
func BenchmarkAttachReplayParallel(b *testing.B) {
	h := New(Options{Host: protocol.Host{Hostname: "bench", Platform: "bench", Arch: "bench"}})
	s, _, err := h.Manager().Create("bench", 80, 24, b.TempDir(), "")
	if err != nil {
		b.Skipf("no shell to start: %v", err)
	}
	b.Cleanup(h.Manager().Shutdown)

	// Fill the ring with build-log-like text so compression is representative.
	line := []byte("ordinary terminal output, words and numbers 12345\n")
	chunk := make([]byte, 32<<10)
	for i := 0; i < len(chunk); i += copy(chunk[i:], line) {
	}
	for range 2 * (1 << 20) / len(chunk) {
		s.Ring().Write(chunk)
	}

	remove := func(c *client) {
		h.mu.Lock()
		if w := h.watches[s.ID]; w != nil {
			now := time.Now()
			if w.controller == c {
				w.drop(now)
				w.removeViewer(c)
				w.giveAway(now, h.idle)
			} else {
				w.removeViewer(c)
			}
		}
		h.mu.Unlock()
	}

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			p := NewPipe()
			c := h.newClient(p.Local())
			c.deflate.Store(true)
			h.attach(c, s, 0)
			remove(c)
			_ = p.Close()
		}
	})
}
