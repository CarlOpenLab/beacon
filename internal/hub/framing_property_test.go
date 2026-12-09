package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/CarlOpenLab/beacon/internal/protocol"
)

// The frames a watcher is sent for a session, taken together, are the bytes the
// program wrote between the watcher's cursor and the end of what the hub read:
// no gap, no repeat, none larger than a peer with the library's default read
// limit will accept, and a resync on the first frame only when the cursor had
// fallen out of the ring. That is the contract a reconnecting client resumes
// on — it drops after frame i, comes back with that frame's cursor, and must
// receive every byte after it exactly once — so it is checked here against the
// bytes themselves rather than against the frames.
func TestSendPiecesCoversTheGap(t *testing.T) {
	r := rand.New(rand.NewPCG(51, 52))
	lengths := []int{0, 1, 2, 15, protocol.MaxOutputChunk - 1, protocol.MaxOutputChunk,
		protocol.MaxOutputChunk + 1, 2 * protocol.MaxOutputChunk, 70<<10 + 3}

	for i := range 3000 {
		from := r.Int64N(1 << 40)
		data := make([]byte, lengths[r.IntN(len(lengths))])
		for j := range data {
			data[j] = byte(r.UintN(256))
		}
		end := from + int64(len(data))
		// A cursor past the end of what was read is a watcher and a hub that
		// disagree about the stream; what the hub does about that is not part
		// of this property, so it is left out of the generator.
		cursor := []int64{
			from - 1 - r.Int64N(1000),         // fell out of the ring
			from,                              // at the start of what was read
			from + int64(r.IntN(len(data)+1)), // somewhere inside it
			end,                               // caught up
		}[r.IntN(4)]

		for _, deflate := range []bool{false, true} {
			c := &client{out: make(chan protocol.Msg, 64), done: make(chan struct{})}
			c.deflate.Store(deflate)
			c.sendPieces("s1", outputPieces(from, data, deflate), cursor, from)
			close(c.out)
			var frames []protocol.Msg
			for m := range c.out {
				frames = append(frames, m)
			}

			wantStart := max(cursor, from)
			want := data[wantStart-from:]
			resync := cursor < from
			if len(want) == 0 && !resync && len(frames) != 0 {
				t.Fatalf("case %d: a caught-up watcher was sent %d frames", i, len(frames))
			}

			var got []byte
			pos := wantStart
			for k, m := range frames {
				raw := m.Data
				if m.Z {
					if !deflate {
						t.Fatalf("case %d: frame %d is compressed for a watcher that did not ask", i, k)
					}
					var err error
					if raw, err = protocol.Inflate(m.Data, protocol.MaxDataInflate); err != nil {
						t.Fatalf("case %d: frame %d does not inflate: %v", i, k, err)
					}
				}
				if m.T != protocol.STOutput || m.SessionID != "s1" || m.Truncated {
					t.Fatalf("case %d: frame %d is %+v", i, k, m)
				}
				if len(m.Data) > protocol.MaxOutputChunk {
					t.Fatalf("case %d: frame %d carries %d bytes, over the %d a peer accepts",
						i, k, len(m.Data), protocol.MaxOutputChunk)
				}
				if m.Resync != (resync && k == 0) {
					t.Fatalf("case %d: frame %d resync=%v, want %v", i, k, m.Resync, resync && k == 0)
				}
				if m.Cursor != pos+int64(len(raw)) {
					t.Fatalf("case %d: frame %d ends at %d, want %d", i, k, m.Cursor, pos+int64(len(raw)))
				}
				pos = m.Cursor
				got = append(got, raw...)
			}
			if pos != end && len(frames) > 0 {
				t.Fatalf("case %d: frames end at %d, want the end of what was read at %d", i, pos, end)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("case %d: watcher at %d (from %d, %d bytes, deflate %v) got %d bytes, want %d",
					i, cursor, from, len(data), deflate, len(got), len(want))
			}
		}
	}
}

// The same contract one level up, through the hub's own flush: three watchers
// at different cursors, some of them behind, some asking for compression and
// some not, with the bytes read out of the ring once for all of them.
func TestFlushGivesEveryWatcherItsOwnGap(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := New(Options{Host: protocol.Host{Hostname: "flush", Platform: "flush", Arch: "flush"}})
	s, _, err := h.Manager().Create("flush", 80, 24, t.TempDir(), "")
	if err != nil {
		t.Skipf("no shell to start: %v", err)
	}
	t.Cleanup(h.Manager().Shutdown)

	type watcher struct {
		c      *client
		frames chan protocol.Msg
	}
	const watchers = 3
	ws := make([]watcher, watchers)
	// The hub's client for a pipe is the one that appeared in its table after
	// that pipe attached. Reading it off the table, one sequential attach at a
	// time, is what keeps a watcher's frames and the cursor this test moves the
	// same client's — an id order is not the order the goroutines were started.
	clientsNow := func() map[*client]bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		out := make(map[*client]bool, len(h.clients))
		for c := range h.clients {
			out[c] = true
		}
		return out
	}
	for i := range ws {
		had := clientsNow()
		p := NewPipe()
		frames := make(chan protocol.Msg, 4096)
		ws[i] = watcher{frames: frames}
		go h.ServeLocal(p.Local())
		go func() {
			for {
				b, err := p.Recv(ctx)
				if err != nil {
					return
				}
				var m protocol.Msg
				if json.Unmarshal(b, &m) == nil {
					frames <- m
				}
			}
		}()
		t.Cleanup(func() { _ = p.Close() })

		hello := protocol.Msg{T: protocol.CTHello, V: protocol.Version}
		if i != 2 {
			hello.Caps = []string{protocol.CapDeflate}
		}
		send(t, p, hello)
		send(t, p, protocol.Msg{T: protocol.CTAttach, SessionID: s.ID, Cursor: s.Ring().End()})
		for {
			m := <-frames
			if m.T == protocol.STAttached {
				break
			}
		}
		h.mu.Lock()
		for c := range h.clients {
			if !had[c] {
				ws[i].c = c
			}
		}
		h.mu.Unlock()
		if ws[i].c == nil {
			t.Fatalf("watcher %d: the hub kept no client for its pipe", i)
		}
	}

	// A shell prints its prompt on its own schedule, and that output is the
	// session's flush rather than this test's: a frame arriving in the middle
	// of a round would be read against the wrong cursor. Wait until the ring
	// has been still for half a second, then throw away the frames that first
	// prompt produced — their bytes are already behind every cursor.
	still, last := 0, s.Ring().End()
	for still < 10 {
		time.Sleep(50 * time.Millisecond)
		if end := s.Ring().End(); end != last {
			last, still = end, 0
		} else {
			still++
		}
	}
	time.Sleep(100 * time.Millisecond)
	drainAll := func(ch chan protocol.Msg) {
		for {
			select {
			case <-ch:
			default:
				return
			}
		}
	}
	for i := range ws {
		drainAll(ws[i].frames)
	}

	r := rand.New(rand.NewPCG(61, 62))
	for round := range 40 {
		n := r.IntN(70 << 10)
		chunk := make([]byte, n)
		for j := range chunk {
			chunk[j] = byte(r.UintN(256))
		}
		s.Ring().Write(chunk)

		// Some watchers fall behind: a cursor left where it was, or put back
		// into history the ring still holds.
		before := make([]int64, watchers)
		start := s.Ring().Start()
		for i := range ws {
			cursor := ws[i].c.cursor(s.ID)
			switch r.IntN(4) {
			case 0: // left behind in history the ring still holds
				cursor = max(start, cursor-r.Int64N(int64(n)+1))
			case 1: // left behind so far that the ring no longer holds it
				cursor = start - 1 - r.Int64N(1000)
			}
			ws[i].c.setCursor(s.ID, cursor)
			before[i] = cursor
		}

		h.flush(s)

		for i := range ws {
			sent := ws[i].c.cursor(s.ID)
			data, from, _ := s.Ring().ReadFrom(before[i])
			if sent > from {
				data = data[:sent-from]
			} else {
				data = nil
			}
			resync := before[i] < from

			var got []byte
			pos := max(before[i], from)
			k := 0
		frames:
			for {
				if len(data) == 0 && !resync {
					select {
					case m := <-ws[i].frames:
						if m.T == protocol.STOutput {
							t.Fatalf("round %d watcher %d: sent %+v with nothing to send", round, i, m)
						}
					default:
					}
					break
				}
				select {
				case m := <-ws[i].frames:
					if m.T != protocol.STOutput {
						continue // a session list or a role frame is not output
					}
					raw := m.Data
					if m.Z {
						if i == 2 {
							t.Fatalf("round %d watcher %d: compressed for a watcher that did not ask", round, i)
						}
						if raw, err = protocol.Inflate(m.Data, protocol.MaxDataInflate); err != nil {
							t.Fatalf("round %d watcher %d: frame does not inflate: %v", round, i, err)
						}
					}
					if len(m.Data) > protocol.MaxOutputChunk {
						t.Fatalf("round %d watcher %d: frame of %d bytes", round, i, len(m.Data))
					}
					if m.Resync != (resync && k == 0) {
						t.Fatalf("round %d watcher %d: frame %d resync=%v, want %v", round, i, k, m.Resync, resync && k == 0)
					}
					if m.Cursor != pos+int64(len(raw)) {
						t.Fatalf("round %d watcher %d: frame %d ends at %d, want %d", round, i, k, m.Cursor, pos+int64(len(raw)))
					}
					pos = m.Cursor
					got = append(got, raw...)
					k++
					if pos == sent || len(data) == 0 {
						break frames
					}
				case <-time.After(20 * time.Second):
					t.Fatalf("round %d watcher %d: timed out waiting for output up to %d", round, i, sent)
				}
			}
			if !bytes.Equal(got, data) {
				t.Fatalf("round %d watcher %d: cursor %d, hub read from %d to %d; got %d bytes, want %d",
					round, i, before[i], from, sent, len(got), len(data))
			}
		}
	}
}

func send(t *testing.T, p *Pipe, m protocol.Msg) {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := p.Send(b); err != nil {
		t.Fatalf("send: %v", err)
	}
}
