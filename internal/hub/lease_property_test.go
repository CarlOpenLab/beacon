package hub

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/CarlOpenLab/beacon/internal/protocol"
)

// The lease is the one rule that makes a shared shell usable: at most one
// client may type, and everyone else is a viewer. This drives the hub's own
// claim, release, input, attach, detach, expiry and disconnect paths with a
// random sequence of acts from three clients — the machine's own window and
// two others — and checks, after every act, what the code says the lease is
// against what the rules say it must be:
//
//   - one controller at most, and a controller is never also a viewer;
//   - the epoch never goes back, and moves whenever the controller does;
//   - a claim without steal is refused while another's lease is live, and
//     honoured when it is free or has lapsed; the machine's own window is never
//     refused;
//   - a client that stops watching, or whose connection drops, does not keep
//     the lease;
//   - a lease let go by anyone but the machine's own window goes home to that
//     window when it is watching, and a release by the window itself leaves the
//     lease free;
//   - input is written for the controller under the current epoch, refused for
//     anyone else, and dropped in silence when it belongs to a handoff already
//     made;
//   - every watcher is told its own role, and the epoch in force with it.
func TestLeaseModel(t *testing.T) {
	r := rand.New(rand.NewPCG(41, 42))
	h := New(Options{Host: protocol.Host{Hostname: "lease", Platform: "lease", Arch: "lease"}})
	s, _, err := h.Manager().Create("lease", 80, 24, t.TempDir(), "")
	if err != nil {
		t.Skipf("no shell to start: %v", err)
	}
	t.Cleanup(h.Manager().Shutdown)
	id := s.ID

	owner := h.ownerClient(newNullTransport())
	peers := []*client{h.newClient(newNullTransport()), h.newClient(newNullTransport())}
	all := append([]*client{owner}, peers...)
	// dropped marks a connection that has gone away for good. Its client is
	// closed, so the hub sends it nothing more; the steps after the drop act
	// through the connections that are still up, as a new frame would come
	// from a client that reconnected rather than from the dead pointer.
	dropped := map[*client]bool{}
	for _, c := range all {
		h.mu.Lock()
		h.clients[c] = struct{}{}
		h.mu.Unlock()
		h.handleAttach(c, id, s.Ring().End())
	}
	t.Cleanup(func() {
		for _, c := range all {
			h.removeClient(c)
		}
	})

	type heard struct {
		role       string
		controller string
		epoch      uint64
	}
	known := map[*client]heard{}
	type state struct {
		controller *client
		held       bool
		epoch      uint64
		viewers    []*client
	}
	snap := func() state {
		h.mu.Lock()
		defer h.mu.Unlock()
		w := h.watches[id]
		return state{
			controller: w.controller,
			held:       w.held(time.Now()),
			epoch:      w.epoch,
			viewers:    append([]*client(nil), w.viewers...),
		}
	}
	watching := func(st state, c *client) bool {
		if st.controller == c {
			return true
		}
		for _, v := range st.viewers {
			if v == c {
				return true
			}
		}
		return false
	}
	// home is where a lease goes when nobody holds it: the machine's own
	// window, when that window is watching.
	home := func(st state) *client {
		if st.controller != nil && st.controller.owner {
			return st.controller
		}
		for _, v := range st.viewers {
			if v.owner {
				return v
			}
		}
		return nil
	}
	drain := func(c *client) []protocol.Msg {
		var out []protocol.Msg
		for {
			select {
			case m := <-c.out:
				out = append(out, m)
			default:
				return out
			}
		}
	}
	for _, c := range all {
		for _, m := range drain(c) {
			if m.T == protocol.STRole {
				known[c] = heard{m.Role, m.Controller, m.Epoch}
			}
		}
	}

	for step := range 6000 {
		var c *client
		for {
			c = all[r.IntN(len(all))]
			if !dropped[c] {
				break
			}
		}
		before := snap()
		may := h.mayControl(c)

		want := before.controller
		epochMoves := false
		wantErr := ""
		var op string

		switch r.IntN(14) {
		case 0, 1, 2, 3:
			steal := r.IntN(3) == 0
			op = fmt.Sprintf("claim(%s, steal=%v)", c.id, steal)
			h.handleClaim(c, id, steal)
			switch {
			case before.controller == c:
				// A claim by the holder is a renewal: nothing moves.
			case !may:
				wantErr = protocol.ErrControlOff
			case !before.held || steal || c.owner:
				want, epochMoves = c, true
			default:
				wantErr = protocol.ErrLeaseHeld
			}
		case 4, 5:
			op = fmt.Sprintf("release(%s)", c.id)
			h.handleRelease(c, id)
			if before.controller == c {
				epochMoves = true
				want = nil
				if !c.owner {
					want = home(before)
				}
			}
		case 6, 7:
			epoch := []uint64{known[c].epoch, before.epoch, 0, r.Uint64N(before.epoch + 2)}[r.IntN(4)]
			op = fmt.Sprintf("input(%s, epoch=%d)", c.id, epoch)
			h.handleInput(c, id, nil, epoch)
			switch {
			case before.controller != c:
				wantErr = protocol.ErrNotController
			case epoch != 0 && epoch != before.epoch:
				// Belonged to a holder that has since been replaced: dropped.
			}
		case 8:
			op = fmt.Sprintf("attach(%s)", c.id)
			h.handleAttach(c, id, s.Ring().End())
			// A client already watching only moves its cursor; the lease is
			// taken by the first watcher of a free session, not by every
			// attach frame a watcher happens to send.
			if before.controller != c && !watching(before, c) && !before.held && may {
				want, epochMoves = c, true
			}
		case 9:
			op = fmt.Sprintf("detach(%s)", c.id)
			h.handleDetach(c, id)
			if before.controller == c {
				epochMoves = true
				// The client that stops watching cannot keep the lease, and
				// cannot be handed it back either.
				want = nil
				for _, v := range before.viewers {
					if v.owner && v != c {
						want = v
					}
				}
			}
		case 10:
			op = "lapse"
			h.mu.Lock()
			if w := h.watches[id]; w != nil && w.controller != nil {
				w.deadline = time.Now().Add(-time.Second)
			}
			h.mu.Unlock()
			h.reapIdleControllers()
			if before.controller != nil {
				epochMoves = true
				want = home(before)
			}
		case 11:
			if c == owner {
				continue
			}
			op = fmt.Sprintf("drop(%s)", c.id)
			dropped[c] = true
			h.removeClient(c)
			if before.controller == c {
				epochMoves = true
				want = home(before)
			}
		case 12:
			op = fmt.Sprintf("control(%v)", !h.ControlAllowed())
			h.SetControlAllowed(!h.ControlAllowed())
			if !h.ControlAllowed() && before.controller != nil && !before.controller.owner {
				epochMoves, want = true, nil
			}
		case 13:
			continue
		}

		after := snap()
		fail := func(format string, args ...any) {
			t.Fatalf("step %d: %s\n before: controller=%v held=%v epoch=%d\n after:  controller=%v held=%v epoch=%d\n %s",
				step, op, name(before.controller), before.held, before.epoch,
				name(after.controller), after.held, after.epoch, fmt.Sprintf(format, args...))
		}

		// One controller, never also a viewer, and every viewer distinct.
		seenViewer := map[*client]bool{}
		for _, v := range after.viewers {
			if v == after.controller {
				fail("the controller is also listed as a viewer")
			}
			if seenViewer[v] {
				fail("%s is listed as a viewer twice", v.id)
			}
			seenViewer[v] = true
		}
		if after.controller != want {
			fail("controller is %v, want %v", name(after.controller), name(want))
		}
		if after.epoch < before.epoch {
			fail("the epoch went back from %d to %d", before.epoch, after.epoch)
		}
		if epochMoves && after.epoch == before.epoch {
			fail("the controller changed and the epoch did not")
		}
		if !epochMoves && after.epoch != before.epoch {
			fail("the epoch moved with nothing changing hands")
		}

		// What the acting client was answered, and what every watcher was told.
		gotErr := ""
		var roleFrames []protocol.Msg
		for _, m := range drain(c) {
			switch m.T {
			case protocol.STError:
				gotErr = m.Code
			case protocol.STRole:
				roleFrames = append(roleFrames, m)
			}
		}
		if gotErr != wantErr {
			fail("%s was answered %q, want %q", c.id, gotErr, wantErr)
		}
		for _, p := range all {
			frames := roleFrames
			if p != c {
				frames = nil
				for _, m := range drain(p) {
					if m.T == protocol.STRole {
						frames = append(frames, m)
					}
				}
			}
			if len(frames) > 0 {
				last := frames[len(frames)-1]
				known[p] = heard{last.Role, last.Controller, last.Epoch}
			}
			if !watching(after, p) || len(frames) == 0 {
				continue
			}
			last := frames[len(frames)-1]
			wantRole := protocol.RoleViewer
			if after.controller == p {
				wantRole = protocol.RoleController
			}
			wantController := ""
			if after.controller != nil {
				wantController = after.controller.id
			}
			if last.Role != wantRole || last.Controller != wantController || last.Epoch != after.epoch {
				fail("%s was told role=%s controller=%s epoch=%d, want role=%s controller=%s epoch=%d",
					p.id, last.Role, last.Controller, last.Epoch, wantRole, wantController, after.epoch)
			}
		}
	}
}

// nullTransport is a client's wire that goes nowhere: the frames the hub sends
// are read straight off the client's outbound queue, which is all a model of
// the lease needs.
type nullTransport struct {
	closed chan struct{}
	once   sync.Once
}

func newNullTransport() *nullTransport { return &nullTransport{closed: make(chan struct{})} }

func (t *nullTransport) Read(ctx context.Context) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (t *nullTransport) Write(ctx context.Context, b []byte) error { return nil }
func (t *nullTransport) Ping(ctx context.Context) error            { return nil }
func (t *nullTransport) Close(reason string) error {
	t.once.Do(func() { close(t.closed) })
	return nil
}

func name(c *client) string {
	if c == nil {
		return "nobody"
	}
	return c.id
}
