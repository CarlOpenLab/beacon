package hub

// A session list is rebuilt for every change on the machine — a program's
// report, a directory, a foreground program — and every rebuild was handed to
// every client. A fleet of agents reporting progress once a second therefore
// gave a phone several full lists a second, each one carrying every row.
//
// The rule these tests hold the hub to: a burst of changes is answered by the
// first list at once and one more at the end of the quiet window, not by one
// list per change. The first has to be immediate, because a client that has
// just asked for a shell is waiting to see it.

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/CarlOpenLab/beacon/internal/protocol"
)

// pipeLists connects a pipe client to h and returns a function that counts the
// session lists it has been sent so far.
func pipeLists(t *testing.T, h *Hub) func(after time.Duration) int {
	t.Helper()
	pipe := NewPipe()
	t.Cleanup(func() { pipe.Close() })
	go h.ServeLocal(pipe.Local())

	lists := make(chan struct{}, 256)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		for {
			b, err := pipe.Recv(ctx)
			if err != nil {
				return
			}
			var m protocol.Msg
			if json.Unmarshal(b, &m) != nil {
				continue
			}
			if m.T == protocol.STSessions {
				select {
				case lists <- struct{}{}:
				default:
				}
			}
		}
	}()

	// A list is only sent to clients already attached, so the first change must
	// not run before this client is one of them.
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.mu.Lock()
		n := len(h.clients)
		h.mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the pipe client was never attached")
		}
		time.Sleep(5 * time.Millisecond)
	}

	return func(after time.Duration) int {
		time.Sleep(after)
		got := 0
		for {
			select {
			case <-lists:
				got++
				continue
			default:
			}
			return got
		}
	}
}

func TestABurstOfChangesIsSentAsOneList(t *testing.T) {
	h := New(Options{})
	t.Cleanup(func() { h.Manager().Shutdown() })
	count := pipeLists(t, h)

	for i := 0; i < 20; i++ {
		h.broadcastSessionsSoon()
	}

	// One at once, one at the end of the window. Not twenty.
	if got := count(SessionsQuiet + 300*time.Millisecond); got != 2 {
		t.Fatalf("lists sent for a burst of 20 changes = %d, want 2", got)
	}
}

// The coalescing must not swallow a change that arrives after the window has
// passed: a quiet machine still reports every change it has.
func TestChangesAfterTheWindowAreSentAtOnce(t *testing.T) {
	h := New(Options{})
	t.Cleanup(func() { h.Manager().Shutdown() })
	count := pipeLists(t, h)

	h.broadcastSessionsSoon()
	time.Sleep(SessionsQuiet + 50*time.Millisecond)
	h.broadcastSessionsSoon()
	if got := count(SessionsQuiet + 300*time.Millisecond); got != 2 {
		t.Fatalf("lists for two changes 300ms apart = %d, want 2", got)
	}
}

// A command is not a signal: the list a person's own action answers with goes
// out now, even in the middle of a burst, because a rename whose echo waits for
// a window looks like a keystroke that did nothing.
func TestACommandIsNotHeldBackByTheWindow(t *testing.T) {
	h := New(Options{})
	t.Cleanup(func() { h.Manager().Shutdown() })
	count := pipeLists(t, h)

	for i := 0; i < 5; i++ {
		h.broadcastSessionsSoon()
	}
	h.broadcastSessions()

	// The burst's first list and the command's own, both well inside the window
	// the rest of the burst is waiting on: the scheduled one is answered by a
	// list that already carries it.
	if got := count(150 * time.Millisecond); got != 2 {
		t.Fatalf("lists inside the window = %d, want 2 (burst's first, command's)", got)
	}
}
