package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"runtime"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/CarlOpenLab/beacon/internal/protocol"
)

// These benchmarks measure the one path that scales with what a user does: a
// chunk of PTY output leaving the hub for every attached client. The chunk is
// written straight into the session's ring — what pump does after its read —
// and the clients are real hub clients over the in-process transport, so the
// frames go through flush, sendOutput, the outbound queue, the writer and the
// marshal, which is everything the hub owns. The PTY read and the socket are
// not in it: they are the same before and after any change to this code.
//
// A consumer at the far end of each pipe does the least work that can still
// tell when a client has caught up: it reads the cursor out of each frame and
// publishes it. Unmarshalling every frame here would measure the consumer.

const benchChunk = 32 << 10

func benchData(kind string) []byte {
	p := make([]byte, benchChunk)
	switch kind {
	case "binary":
		r := rand.New(rand.NewPCG(1, 2))
		for i := range p {
			p[i] = byte(r.UintN(256))
		}
	default: // text: what a build log looks like
		line := []byte("ordinary terminal output, words and numbers 12345\n")
		for i := 0; i < len(p); i += copy(p[i:], line) {
		}
	}
	return p
}

type benchClient struct {
	p      *Pipe
	cursor atomic.Int64
	done   chan struct{}
}

func (c *benchClient) drain(ctx context.Context) {
	defer close(c.done)
	for {
		b, err := c.p.Recv(ctx)
		if err != nil {
			return
		}
		i := bytes.Index(b, []byte(`"cursor":`))
		if i < 0 {
			continue
		}
		rest := b[i+len(`"cursor":`):]
		j := 0
		for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
			j++
		}
		if n, err := strconv.ParseInt(string(rest[:j]), 10, 64); err == nil {
			c.cursor.Store(n)
		}
	}
}

func (c *benchClient) send(tb testing.TB, m protocol.Msg) {
	tb.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		tb.Fatalf("marshal: %v", err)
	}
	if err := c.p.Send(b); err != nil {
		tb.Fatalf("send: %v", err)
	}
}

// waitCursor blocks until the client has been sent everything up to want.
func (c *benchClient) waitCursor(want int64) {
	for c.cursor.Load() < want {
		runtime.Gosched()
	}
}

func benchFanout(b *testing.B, clients int, deflate bool, kind string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := New(Options{Host: protocol.Host{Hostname: "bench", Platform: "bench", Arch: "bench"}})
	s, _, err := h.Manager().Create("bench", 80, 24, b.TempDir(), "")
	if err != nil {
		b.Skipf("no shell to start: %v", err)
	}
	b.Cleanup(h.Manager().Shutdown)

	cs := make([]*benchClient, clients)
	for i := range cs {
		p := NewPipe()
		c := &benchClient{p: p, done: make(chan struct{})}
		cs[i] = c
		go h.ServeLocal(p.Local())
		go c.drain(ctx)
		b.Cleanup(func() { _ = p.Close() })

		var caps []string
		if deflate {
			caps = []string{protocol.CapDeflate}
		}
		c.send(b, protocol.Msg{T: protocol.CTHello, V: protocol.Version, Caps: caps})
		c.send(b, protocol.Msg{T: protocol.CTAttach, SessionID: s.ID, Cursor: -1})
		// Attach answers with the replay and an attached frame; waiting for the
		// cursor to stand at the ring's end is waiting for both.
		c.waitCursor(s.Ring().End())
	}

	data := benchData(kind)
	var total int64
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		s.Ring().Write(data)
		total += int64(len(data))
		h.flush(s)
		for _, c := range cs {
			c.waitCursor(total)
		}
	}
	b.StopTimer()
	_ = total
}

func BenchmarkFanout(b *testing.B) {
	for _, kind := range []string{"text", "binary"} {
		for _, deflate := range []bool{false, true} {
			for _, clients := range []int{1, 4, 8} {
				b.Run(fmt.Sprintf("%s/deflate=%t/clients=%d", kind, deflate, clients), func(b *testing.B) {
					benchFanout(b, clients, deflate, kind)
				})
			}
		}
	}
}
