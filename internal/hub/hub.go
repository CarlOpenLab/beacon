// Package hub multiplexes many PTY sessions onto one WebSocket per client and
// decides who is allowed to type.
//
// Two rules shape everything here:
//
//   - attach/detach (is this client watching?) is separate from create/close
//     (does the process exist?). A client that goes away never kills a shell.
//   - a session has at most one controller. Viewers get a read-only mirror.
//     A PTY has a single cols/rows pair, and letting every client resize it
//     makes the screen thrash; letting every client type makes a phone in a
//     pocket interfere with the desktop.
package hub

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/CarlOpenLab/beacon/internal/diag"
	"github.com/CarlOpenLab/beacon/internal/protocol"
	"github.com/CarlOpenLab/beacon/internal/session"
)

const (
	// outboundQueue is how many frames may be in flight to one client before
	// it is considered too slow to keep.
	outboundQueue = 512
	writeTimeout  = 15 * time.Second
	pingInterval  = 30 * time.Second
	pingTimeout   = 10 * time.Second

	// DefaultIdleController is how long a controller may sit silent before it
	// loses control, so a phone left in a pocket cannot lock the desktop out.
	DefaultIdleController = 30 * time.Minute
)

// hubCaps is what this daemon can do beyond the original wire. It is answered
// in the hello, and a client uses only what it also announced: a build that
// knows neither sees exactly the frames it always did.
var hubCaps = []string{protocol.CapFile, protocol.CapDeflate}

// Options configures a Hub.
type Options struct {
	// Host is reported to clients in the handshake.
	Host protocol.Host
	// OriginPatterns widens the WebSocket Origin check beyond same-origin.
	// Only needed when a dev server on another port talks to the daemon.
	OriginPatterns []string
	// Token, when set, is required from every client.
	Token string
	// IdleTimeout overrides DefaultIdleController.
	IdleTimeout time.Duration
	// ControlOff starts the hub with every client but this machine's own window
	// refused a shell's lease. Joining a relay is the consent to be driven from
	// elsewhere, which is why the zero value allows it; this is the switch a
	// person flips when the shells on this machine should be theirs alone. It can
	// be changed while the hub runs through SetControlAllowed.
	ControlOff bool
	// SessionsFile, when set, is where the hub writes down the shells it has so a
	// start after a restart can offer them back: see internal/session.Manifest.
	// Empty means nothing is written down, which is what tests and any hub that
	// is not a machine's own get. One file is one machine's shells — a tfd and a
	// desktop window on the same host must not share one, or each would offer
	// back the other's rows.
	SessionsFile string
}

// Hub owns the sessions on one machine and every connected client.
type Hub struct {
	mgr  *session.Manager
	opts Options
	host protocol.Host
	idle time.Duration

	mu      sync.Mutex
	clients map[*client]struct{}
	watches map[string]*watch
	nextSeq int

	// dismissed holds the sessions a client closed by closing its tab, keyed by
	// session id, from the close frame to the exit it produces. The flag rides
	// the exit frame so every client drops the tab; a session killed by 结束 is
	// not in here, and its exit leaves the tab where its last lines are read.
	// Written under mu like everything else a frame can change.
	dismissed map[string]bool

	// announced is the sessions a session list may name. A create puts its
	// shell in the manager before the asking client is told which id it got,
	// and this process broadcasts lists from every session's watcher: a list
	// that carried the new shell in that window made the asking client mount it
	// as a second tab while the tab that asked for it was still unnamed. The
	// create announces the session after its answer is on the wire, so no list
	// can name it earlier. Written under mu.
	announced map[string]bool

	// sessionsAt is when a session list last went out, and sessionsTimer is the
	// pending send that collapses a burst into one. A list is rebuilt for every
	// change — a report, a directory, a foreground program — and a fleet of
	// agents reporting progress once a second would otherwise hand every client,
	// a phone included, a full list several times a second. Written under mu.
	sessionsAt    time.Time
	sessionsTimer *time.Timer

	// allowControl is whether a client that is not this machine's own window may
	// be given a shell's lease. It is read and written under mu, like everything
	// else a client's frame can change while other clients are being served.
	allowControl bool
}

// watch is the hub-side attachment state for one session.
type watch struct {
	controller *client
	viewers    []*client

	// epoch counts every change of who holds the lease. Input, resize and
	// close carry the epoch they were sent under; a frame whose epoch is not
	// the current one belonged to a holder that has since been replaced and is
	// dropped, so nothing lands after a handoff.
	epoch uint64

	// deadline is when the holder's lease lapses. Every input renews it, and
	// the janitor releases the lease once it passes, so a controller whose
	// network died cannot lock the machine out of its own shell.
	deadline  time.Time
	lastInput time.Time
}

// held reports whether the lease is held right now: a controller that exists
// and whose deadline has not passed.
func (w *watch) held(now time.Time) bool {
	return w.controller != nil && now.Before(w.deadline)
}

// take moves the lease to c, whoever held it before. The epoch is bumped so
// the previous holder's in-flight input dies with the handoff.
func (w *watch) take(c *client, now time.Time, ttl time.Duration) (prev *client) {
	prev = w.controller
	if prev != nil && prev != c {
		w.viewers = append(w.viewers, prev)
	}
	w.removeViewer(c)
	w.controller = c
	w.epoch++
	w.lastInput, w.deadline = now, now.Add(ttl)
	return prev
}

// drop releases the lease, whoever held it, and bumps the epoch so the
// departing holder's frames stop landing.
func (w *watch) drop(now time.Time) (prev *client) {
	prev = w.controller
	if prev != nil {
		w.controller = nil
		if !w.hasViewer(prev) {
			w.viewers = append(w.viewers, prev)
		}
	}
	w.epoch++
	w.deadline = time.Time{}
	return prev
}

// giveAway hands a lease nobody holds to the machine's own window when it is
// watching. A shell of this machine's is this machine's to type in, so a lease
// that was let go — a client that stopped driving it, a holder whose connection
// dropped, a lease that lapsed — comes home instead of leaving the shell of a
// machine mute with nothing on screen to say why. Callers hold mu; it reports
// whether the lease moved.
func (w *watch) giveAway(now time.Time, ttl time.Duration) bool {
	if w.controller != nil {
		return false
	}
	for _, c := range w.viewers {
		if !c.owner {
			continue
		}
		w.take(c, now, ttl)
		return true
	}
	return false
}

// renew pushes the holder's deadline out on input it actually sent.
func (w *watch) renew(now time.Time, ttl time.Duration) {
	w.lastInput = now
	w.deadline = now.Add(ttl)
}

// instanceSeq tells two hubs in one process apart. In production a process
// hosts one hub, so the process itself is the instance; a test that runs two
// machines side by side is the reason a hub needs its own number.
var instanceSeq atomic.Uint64

func New(opts Options) *Hub {
	idle := opts.IdleTimeout
	if idle <= 0 {
		idle = DefaultIdleController
	}
	// The instance names this running hub, not the process that started it: two
	// links that reach the same hub are one machine even when they were enrolled
	// twice, and two hubs are two machines even when a test put them in one
	// process.
	if opts.Host.Instance == "" {
		opts.Host.Instance = fmt.Sprintf("%s/%d", diag.Instance(), instanceSeq.Add(1))
	}
	origins := opts.OriginPatterns
	if len(origins) == 0 {
		origins = nil
	}
	h := &Hub{
		mgr:          session.NewManager(),
		opts:         opts,
		host:         opts.Host,
		idle:         idle,
		allowControl: !opts.ControlOff,
		clients:      map[*client]struct{}{},
		dismissed:    map[string]bool{},
		announced:    map[string]bool{},
		watches:      map[string]*watch{},
	}
	// The shells of the last run, if a binary asked for them to be kept.
	h.writeDownSessions(opts.SessionsFile)
	return h
}

// writeDownSessions points the manager at the file the shells are kept in. A
// file that cannot be read is reported and left alone: the hub starts with no
// memory rather than refusing to run or overwriting a manifest it could not
// understand.
func (h *Hub) writeDownSessions(path string) {
	if path == "" {
		return
	}
	manifest, err := session.OpenManifest(path)
	if err != nil {
		diag.Warnf("hub", "sessions at %s are unreadable, starting without them: %v", path, err)
		return
	}
	h.mgr.Persist(manifest)
}

// Manager exposes the session set, mainly so a caller can shut it down.
func (h *Hub) Manager() *session.Manager { return h.mgr }

// Host is what this hub reports about the machine in the handshake: the same
// value every client receives, and the one the relay's member link announces so
// the roster can say which build a machine runs.
func (h *Hub) Host() protocol.Host { return h.host }

// ControlAllowed reports whether a client that is not this machine's own window
// may be given a shell's lease.
func (h *Hub) ControlAllowed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.allowControl
}

// SetControlAllowed turns other clients' control of this machine on or off.
//
// The machine's own window is never affected — it is the machine's shell, and a
// switch on a machine must not lock the machine out of itself. Turning it off
// takes the lease from whoever else holds one, drops that client to a viewer and
// bumps the epoch in the same frame, so a controller that was just revoked
// cannot land one more keystroke; a client that claims afterwards, or asks for a
// shell of its own, is refused with ControlOff and can still watch.
func (h *Hub) SetControlAllowed(on bool) {
	type revoked struct {
		id    string
		who   *client
		epoch uint64
	}
	h.mu.Lock()
	if h.allowControl == on {
		h.mu.Unlock()
		return
	}
	h.allowControl = on
	var lost []revoked
	if !on {
		now := time.Now()
		for id, w := range h.watches {
			if w.controller == nil || w.controller.owner {
				continue
			}
			prev := w.drop(now)
			if prev != nil {
				lost = append(lost, revoked{id: id, who: prev, epoch: w.epoch})
			}
		}
	}
	h.mu.Unlock()

	for _, r := range lost {
		r.who.send(roleMsg(r.id, protocol.RoleViewer, "", r.epoch))
	}
	for _, r := range lost {
		h.broadcastRole(r.id)
	}
	if len(lost) > 0 {
		h.broadcastSessions()
	}
}

// mayControl reports whether c may be given a shell's lease. The machine's own
// window always may, because it is the machine; every other client may while
// this machine allows being driven from elsewhere. Callers hold mu.
func (h *Hub) mayControl(c *client) bool {
	return c.owner || h.allowControl
}

// Run drives the janitor that releases idle controllers until ctx is done.
//
// The end of ctx is also the end of every shell this hub hosts. A PTY has no
// owner but this hub: a shell left behind when the hub stops is one no client
// can reach, holding a PTY device the machine cannot hand out again — and a
// machine only has so many. macOS allows 511, so a program that starts and
// drops hubs — a test suite running a case twenty times, a window reopening
// after a crash — takes the system's own terminals down with it: Ghostty's next
// window is refused a PTY. The daemon has always ended its sessions when its
// context ends; the desktop's hub now keeps the same promise.
func (h *Hub) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			// A list scheduled for the end of the quiet window has nobody left to
			// tell, and the sessions it would describe are about to end.
			h.mu.Lock()
			if h.sessionsTimer != nil {
				h.sessionsTimer.Stop()
				h.sessionsTimer = nil
			}
			h.mu.Unlock()
			h.mgr.Shutdown()
			return
		case <-t.C:
			h.reapIdleControllers()
		}
	}
}

// Reap runs one pass of the janitor. Run drives it every minute; a test that
// needs a lease to lapse now calls this rather than sleeping out the timeout.
func (h *Hub) Reap() { h.reapIdleControllers() }

// reapIdleControllers releases every lease whose deadline has passed. It is the
// same janitor as before the lease existed, now keyed on the deadline the
// holder's own input renews: a silent controller loses the shell rather than
// locking everyone out of it.
func (h *Hub) reapIdleControllers() {
	type eviction struct {
		c     *client
		id    string
		epoch uint64
	}
	var out []eviction

	h.mu.Lock()
	now := time.Now()
	for id, w := range h.watches {
		// Nothing to release without a holder, and nothing to release while the
		// holder's lease is live: its own input is renewing it.
		if w.controller == nil || w.held(now) {
			continue
		}
		c := w.drop(now)
		w.giveAway(now, h.idle)
		out = append(out, eviction{c: c, id: id, epoch: w.epoch})
	}
	h.mu.Unlock()

	for _, e := range out {
		e.c.send(roleMsg(e.id, protocol.RoleViewer, "", e.epoch))
		h.broadcastRole(e.id)
	}
}

// broadcastRole tells every client watching a session what the lease looks
// like now and what it means for them, so a client that was not the one
// demoted still learns it may claim.
func (h *Hub) broadcastRole(id string) {
	h.mu.Lock()
	w := h.watches[id]
	if w == nil {
		h.mu.Unlock()
		return
	}
	// Each watcher is told its own role: a viewer that is sent the
	// controller's role would believe it holds a shell it cannot type into.
	msgs := make([]struct {
		c   *client
		msg protocol.Msg
	}, 0, len(w.viewers)+1)
	for _, c := range w.attached() {
		msgs = append(msgs, struct {
			c   *client
			msg protocol.Msg
		}{c, roleMsg(id, w.roleOf(c), w.controllerID(), w.epoch)})
	}
	h.mu.Unlock()

	for _, m := range msgs {
		m.c.send(m.msg)
	}
}

// ServeHTTP upgrades the request and serves one client for its lifetime.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.opts.Token != "" && !h.tokenOK(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: h.opts.OriginPatterns,
	})
	if err != nil {
		return
	}
	// Outbound replay is chunked (see outputPieces), but inbound is not: a paste
	// into a browser client arrives as one input frame, and a large one would
	// hit the library's 32 KiB default and close the socket.
	conn.SetReadLimit(protocol.MaxMessageBytes)
	h.serve(wsTransport{conn})
}

func (h *Hub) tokenOK(r *http.Request) bool {
	got := r.URL.Query().Get("token")
	if got == "" {
		got = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(h.opts.Token)) == 1
}

// ServeTransport attaches one client over an arbitrary transport and returns
// when it goes away. The relay agent uses this to project a remote viewer onto
// this hub, so a session controlled from the internet is arbitrated by exactly
// the same code as one controlled from the same machine.
func (h *Hub) ServeTransport(tp Transport) {
	h.serve(tp)
}

// ServeLocal attaches the machine's own client — the desktop window's — over an
// in-process transport. It is an ordinary client in every way (the same frames,
// the same arbitration) with one difference recorded: it is the owner, so
// taking a shell back from a remote controller needs no confirmation.
func (h *Hub) ServeLocal(tp Transport) {
	h.serveClient(h.ownerClient(tp))
}

func (h *Hub) serve(tp Transport) {
	h.serveClient(h.newClient(tp))
}

func (h *Hub) serveClient(c *client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); c.writeLoop(ctx) }()
	go func() { defer wg.Done(); c.heartbeat(ctx) }()

	c.readLoop(ctx)

	cancel()
	c.close("connection closed")
	wg.Wait()
	h.removeClient(c)
}

// handle routes one decoded frame.
func (h *Hub) handle(c *client, m protocol.Msg) {
	// A compressed frame is unpacked before anything reads it, so each frame
	// handler below sees the bytes it always saw. The limit is a ceiling on what
	// one frame may expand to, not on what a paste may be: chunks are small.
	if m.Z && len(m.Data) > 0 {
		data, err := protocol.Inflate(m.Data, protocol.MaxDataInflate)
		if err != nil {
			c.fail(protocol.ErrBadRequest, "compressed frame: "+err.Error(), m.SessionID)
			return
		}
		m.Data, m.Z = data, false
	}
	switch m.T {
	case protocol.CTHello:
		if m.V != 0 && m.V != protocol.Version {
			c.fail(protocol.ErrProtocol, fmt.Sprintf(
				"protocol version %d is not supported (this daemon speaks %d)", m.V, protocol.Version), "")
			return
		}
		c.negotiated(m.Caps)
		host := h.host
		c.send(protocol.Msg{
			T:        protocol.STHello,
			V:        protocol.Version,
			Host:     &host,
			Caps:     hubCaps,
			Sessions: h.listSummaries(),
		})
	case protocol.CTList:
		c.send(protocol.Msg{
			T:        protocol.STSessions,
			ReqID:    m.ReqID,
			Sessions: h.listSummaries(),
		})
	case protocol.CTCreate:
		h.handleCreate(c, m)
	case protocol.CTAttach:
		h.handleAttach(c, m.SessionID, m.Cursor)
	case protocol.CTDetach:
		h.handleDetach(c, m.SessionID)
	case protocol.CTInput:
		h.handleInput(c, m.SessionID, m.Data, m.Epoch)
	case protocol.CTResize:
		h.handleResize(c, m.SessionID, m.Cols, m.Rows, m.Epoch)
	case protocol.CTClaim:
		h.handleClaim(c, m.SessionID, m.Steal)
	case protocol.CTRelease:
		h.handleRelease(c, m.SessionID)
	case protocol.CTClose:
		h.handleClose(c, m.SessionID, m.Epoch, m.Keep)
	case protocol.CTRename:
		h.handleRename(c, m.SessionID, m.Title)
	case protocol.CTFilePut:
		h.handleFilePut(c, m)
	case protocol.CTFileChunk:
		h.handleFileChunk(c, m)
	case protocol.CTFileDone:
		h.handleFileDone(c, m)
	case "":
		c.fail(protocol.ErrProtocol, "frame has no type field", "")
	default:
		c.fail(protocol.ErrProtocol, "unknown frame type: "+m.T, m.SessionID)
	}
}

// handleRename sets a session's title: the name every client's tab and row
// reads for it, in place of the shell's program and number. An empty title
// clears it, which is how a shell goes back to being "zsh 2".
//
// The lease is not consulted. A title is a label on a shell everybody watching
// sees, not the keyboard: a viewer on a phone renaming the shell it is reading
// is a person naming what they are looking at, and the machine's own window can
// name it back. What the lease guards — typing, resizing, ending — is elsewhere.
func (h *Hub) handleRename(c *client, id, title string) {
	s, ok := h.mgr.Get(id)
	if !ok || !s.Alive() {
		c.fail(protocol.ErrNoSession, "no live session named "+id, id)
		return
	}
	s.SetTitle(strings.TrimSpace(title))
	// Every client hears it, so a rename on one is a rename on all of them.
	h.broadcastSessions()
}

func (h *Hub) handleCreate(c *client, m protocol.Msg) {
	// A shell on this machine is this machine's to hand out: with control off, a
	// client that may not type into a shell may not start one either.
	h.mu.Lock()
	allowed := h.mayControl(c)
	h.mu.Unlock()
	if !allowed {
		c.fail(protocol.ErrControlOff,
			"this machine does not allow other clients to start shells on it", m.SessionID)
		return
	}
	// The session is made quietly and announced in order: the client that asked
	// for it is told which shell it got before the session list puts that shell
	// in front of everyone else, so its pending tab becomes the tab watching it
	// rather than a second tab for the same shell.
	id := m.SessionID
	if id == "" {
		id = h.newSessionID()
	}
	s, reused, err := h.create(id, m.Cols, m.Rows, m.Cwd, m.Shell, m.From)
	if err != nil {
		// The failure a create can have is the one that leaves a client waiting
		// with nothing to show: no session was made, so there is no session
		// line to read it off. Name the request and the reason here, where the
		// directory the shell was asked to open in is still known.
		diag.Warnf("hub", "create failed session=%s client=%s cols=%d rows=%d shell=%q cwd=%q from=%s: %v",
			id, c.id, m.Cols, m.Rows, m.Shell, m.Cwd, m.From, err)
		c.fail(protocol.ErrBadRequest, err.Error(), id)
		return
	}
	diag.Infof("hub", "create session=%s client=%s cols=%d rows=%d shell=%q cwd=%q from=%s",
		s.ID, c.id, m.Cols, m.Rows, m.Shell, m.Cwd, m.From)
	// A shell reopened under the name it had keeps that name. The title is set
	// before the created answer and the announcement, so the first list a client
	// reads already carries it and the row does not blink back to the program's
	// name between the create and the shell's first title report.
	if title := strings.TrimSpace(m.Title); title != "" {
		s.SetTitle(title)
	}
	c.send(protocol.Msg{T: protocol.STCreated, SessionID: s.ID})
	// The answer is on this client's wire before any list may name the shell.
	// A list that arrives first is mounted as a second tab by the client, which
	// is still waiting for the id it has just been sent.
	h.announce(s.ID)
	h.attach(c, s, 0)
	// The watcher is what puts the session in a session list, and it starts
	// only after the client that asked for the shell has been told which one it
	// got and has been attached. A list that arrives first makes that client
	// mount the shell as a second tab, because the tab it opened for the create
	// is still waiting for the id.
	if !reused {
		go h.watchSession(s)
	}
}

func (h *Hub) handleAttach(c *client, id string, cursor int64) {
	s, ok := h.mgr.Get(id)
	if !ok {
		diag.Warnf("hub", "attach refused: no session session=%s client=%s cursor=%d", id, c.id, cursor)
		c.fail(protocol.ErrNoSession, "no live session named "+id, id)
		return
	}
	h.attach(c, s, cursor)
}

// attach registers c as a watcher of s and catches it up to cursor.
//
// A client that is already watching keeps its role and only moves its cursor.
// Otherwise the first watcher of an unclaimed session becomes the controller
// and everyone after it is a viewer.
func (h *Hub) attach(c *client, s *session.Session, cursor int64) {
	if cursor < 0 {
		cursor = 0
	}
	// A client that is already watching keeps its role and only moves its
	// cursor. For a new watcher, read and compress the replay before taking the
	// hub's lock, the way flush does: a reconnect replays up to the whole ring —
	// 1 MiB in sixty-four frames, each deflated — and holding h.mu through that
	// stalled every other client of every session for as long as it took. An
	// existing watcher's read stays under the lock so a concurrent flush cannot
	// move its cursor while the bytes are being prepared.
	h.mu.Lock()
	w := h.watches[s.ID]
	already := w != nil && (w.controller == c || w.hasViewer(c))
	h.mu.Unlock()

	var (
		data      []byte
		from      int64
		truncated bool
		pieces    []outPiece
	)
	if !already {
		data, from, truncated = s.Ring().ReadFrom(cursor)
		if len(data) > 0 {
			pieces = outputPieces(from, data, c.deflate.Load())
		}
	}
	next := from + int64(len(data))

	// Somebody is looking at the session: whatever it was waiting to tell them
	// has been told.
	s.Viewed()

	h.mu.Lock()
	w = h.watches[s.ID]
	if w == nil {
		w = &watch{lastInput: time.Now()}
		h.watches[s.ID] = w
	}

	promoted := false
	now := time.Now()
	switch {
	case w.controller == c:
		w.renew(now, h.idle)
	case w.hasViewer(c):
		// Already watching; only the cursor moves.
	case !w.held(now) && h.mayControl(c):
		// Unclaimed, or the holder's lease has lapsed: the first watcher takes
		// it, as the machine's own window does when it opens a shell. A machine
		// that allows no other clients to control it leaves them watching.
		w.take(c, now, h.idle)
		promoted = true
	default:
		w.viewers = append(w.viewers, c)
	}

	if already {
		data, from, truncated = s.Ring().ReadFrom(cursor)
		next = from + int64(len(data))
		if len(data) > 0 {
			pieces = outputPieces(from, data, c.deflate.Load())
		}
	}
	c.setCursor(s.ID, next)
	// The serving side of a blank pane: this is the hub saying it sent the
	// replay, and how much of it. A viewer that reports no bytes and a hub that
	// reports sending them is a loss in between — the relay's queue, the wire,
	// or the client's routing — rather than an empty ring.
	diag.Infof("hub", "attach session=%s client=%s owner=%t cursor=%d replay_from=%d bytes=%d truncated=%t cursor_after=%d",
		s.ID, c.id, c.owner, cursor, from, len(data), truncated, next)

	sum := h.summaryLocked(s)
	c.send(protocol.Msg{
		T:         protocol.STAttached,
		SessionID: s.ID,
		Session:   &sum,
		Cursor:    next,
		Truncated: truncated,
	})
	if len(data) > 0 {
		c.sendPieces(s.ID, pieces, cursor, from)
	}
	role := roleMsg(s.ID, w.roleOf(c), w.controllerID(), w.epoch)
	var peers []*client
	if promoted {
		peers = w.others(c)
	}
	h.mu.Unlock()

	c.send(role)
	for _, p := range peers {
		p.send(roleMsg(s.ID, protocol.RoleViewer, c.id, w.epoch))
	}
	h.broadcastSessions()
	// Output that landed between the read above and this watcher joining has
	// no change signal left to carry it: whoever consumed the signal flushed
	// before c was in the room. Deliver the gap now; the cursor keeps it from
	// being sent twice.
	if !already && s.Ring().End() > next {
		h.flush(s)
	}
}

func (h *Hub) handleDetach(c *client, id string) {
	h.mu.Lock()
	w := h.watches[id]
	freed := w != nil && w.controller == c
	if w != nil {
		if freed {
			// A client that stops watching cannot hold the lease: it is
			// released, and everyone still watching is told, as they are when
			// the holder's connection drops. The machine's own window takes it
			// when it is watching, so the shell stays usable there.
			//
			// The departing client comes out of the viewer list before the
			// lease is given away: drop puts a controller back among the
			// viewers, and handing the lease to this very client — the
			// machine's own window does own one — would leave it holding a
			// shell it just said it stopped watching.
			now := time.Now()
			w.drop(now)
			w.removeViewer(c)
			w.giveAway(now, h.idle)
		} else {
			w.removeViewer(c)
		}
	}
	h.mu.Unlock()
	diag.Infof("hub", "detach session=%s client=%s released_lease=%t", id, c.id, freed)
	// The session itself is untouched: that is the whole point of detach.
	if freed {
		h.broadcastRole(id)
	}
	h.broadcastSessions()
}

func (h *Hub) handleInput(c *client, id string, data []byte, epoch uint64) {
	s, ok := h.mgr.Get(id)
	if !ok {
		c.fail(protocol.ErrNoSession, "no live session named "+id, id)
		return
	}
	switch h.controlFor(c, id, epoch) {
	case controlHeld:
		if err := s.Write(data); err != nil {
			c.fail(protocol.ErrNoSession, err.Error(), id)
		}
	case controlFree:
		// Answered loudly, like the viewer's case below: the client can be
		// offered the lease, and a claim on a free one is honoured at once. The
		// sentence must not name a controller — there is none — and it must not
		// send the person at the keyboard looking for one.
		c.fail(protocol.ErrNotController,
			"nobody holds "+id+"; claim it to type", id)
	case controlLost:
		// Answered loudly: the client is a viewer and can be offered the lease.
		c.fail(protocol.ErrNotController,
			"another client controls "+id+"; claim it first", id)
	case controlStale:
		// Dropped in silence. This client held the lease a moment ago and has
		// already been told it lost it; its frame belonged to the handoff.
	}
}

func (h *Hub) handleResize(c *client, id string, cols, rows int, epoch uint64) {
	s, ok := h.mgr.Get(id)
	if !ok {
		c.fail(protocol.ErrNoSession, "no live session named "+id, id)
		return
	}
	if h.controlFor(c, id, epoch) != controlHeld {
		return
	}
	if err := s.Resize(cols, rows); err != nil {
		c.fail(protocol.ErrBadSize, err.Error(), id)
		return
	}
	// A resize is news to every watcher, not only the one that asked for it.
	// The screen belongs to the shell, and the window driving it just gave the
	// shell a new size: the other clients lay the same bytes out at that size
	// (their panes are windows onto this screen, not terminals of their own), so
	// a viewer that is not told would go on drawing the shell at the width it
	// had a moment ago — every line wrapped where the shell no longer wraps it.
	h.broadcastSessions()
}

// control is what a frame bearing an epoch is entitled to.
type control int

const (
	controlHeld  control = iota // the sender holds the lease, at this epoch
	controlFree                 // nobody holds it: released, lapsed, or never claimed
	controlLost                 // another client holds it
	controlStale                // the sender held it, at an epoch now past
)

// controlFor decides what a frame from c may do, renewing the lease when it
// may act. Input from a viewer is answered loudly rather than dropped, so a
// client can offer "take control"; input from a holder that has just been
// replaced is dropped, because the role frame already told it so.
//
// A frame carrying no epoch is from a client that does not speak the lease at
// all: it is checked against the controller alone, exactly as every client was
// before the lease existed. Epochs start at 1, so a zero is never a current
// one and the two cannot be confused.
func (h *Hub) controlFor(c *client, id string, epoch uint64) control {
	h.mu.Lock()
	defer h.mu.Unlock()
	w := h.watches[id]
	if w == nil || w.controller == nil {
		// A shell nobody is driving. Not the same thing as one somebody else is
		// driving: the refusal a client gets has to tell them apart, because one
		// of them sends a person looking for another person.
		return controlFree
	}
	if w.controller != c {
		return controlLost
	}
	if epoch != 0 && epoch != w.epoch {
		return controlStale
	}
	w.renew(time.Now(), h.idle)
	return controlHeld
}

// requireControl reports whether c may act on the session at the given epoch,
// answering the caller with a not_controller error when it may not. Input from
// a viewer is rejected loudly rather than dropped, so a client can offer "take
// control".
//
// The refusal says who has the shell, or that nobody does: a free lease is a
// shell this client can take with a plain claim, and telling it that "another
// client controls" a shell nobody holds is the kind of message that sends
// somebody looking for a person who is not there.
func (h *Hub) requireControl(c *client, id string, epoch uint64) bool {
	switch h.controlFor(c, id, epoch) {
	case controlHeld:
		return true
	case controlFree:
		c.fail(protocol.ErrNotController,
			"nobody holds "+id+"; claim it first", id)
	case controlStale:
		// This client *is* the controller, one handoff behind: its frame belongs
		// to a moment that has passed, and the next one, at the epoch it has by
		// then been told, is the one that lands.
		c.fail(protocol.ErrNotController,
			"the lease on "+id+" has moved; retry at the epoch you were last given", id)
	default:
		c.fail(protocol.ErrNotController,
			"another client controls "+id+"; claim it first", id)
	}
	return false
}

// handleClaim takes the lease. A claim for a lease nobody holds, or one whose
// deadline has passed, is honoured at once. A claim against a live holder is
// refused with ErrLeaseHeld unless it carries Steal — taking a shell from
// under someone is a thing a person asks for, not something a stray click
// does. The machine the PTY runs on is the exception its own window needs: its
// claim is always honoured, because it is the machine's shell.
func (h *Hub) handleClaim(c *client, id string, steal bool) {
	if _, ok := h.mgr.Get(id); !ok {
		c.fail(protocol.ErrNoSession, "no live session named "+id, id)
		return
	}

	h.mu.Lock()
	w := h.watches[id]
	if w == nil {
		w = &watch{}
		h.watches[id] = w
	}
	now := time.Now()
	var prev *client
	switch {
	case w.controller == c:
		// Already mine: a claim is a renewal, and the epoch does not move.
		w.renew(now, h.idle)
	case !h.mayControl(c):
		// This machine does not allow other clients to control it. The claim is
		// answered rather than dropped, so the client can say so on screen.
		h.mu.Unlock()
		c.fail(protocol.ErrControlOff,
			"this machine does not allow other clients to control its shells", id)
		return
	case !w.held(now) || steal || c.owner:
		prev = w.take(c, now, h.idle)
	default:
		holder := w.controllerID()
		until := w.deadline.Format("15:04:05")
		h.mu.Unlock()
		c.fail(protocol.ErrLeaseHeld,
			holder+" holds this shell until "+until+"; steal it to take it anyway", id)
		return
	}
	epoch := w.epoch
	h.mu.Unlock()

	if prev != nil && prev != c {
		prev.send(roleMsg(id, protocol.RoleViewer, c.id, epoch))
	}
	c.send(roleMsg(id, protocol.RoleController, c.id, epoch))
	h.broadcastRole(id)
	h.broadcastSessions()
}

func (h *Hub) handleRelease(c *client, id string) {
	h.mu.Lock()
	w := h.watches[id]
	released := false
	if w != nil && w.controller == c {
		now := time.Now()
		w.drop(now)
		// The lease goes home to the machine's own window, but not to the client
		// that just let it go: giveAway looks for an owner among the watchers, and
		// drop has just put this one there. Handing it straight back would make a
		// release a no-op for the machine's own window — which is the client that
		// releases most, since it is the one that holds its own shells by default.
		if !c.owner {
			w.giveAway(now, h.idle)
		}
		released = true
	}
	h.mu.Unlock()

	if released {
		// Everyone watching is told its own role, which is how a client that
		// just let a shell go learns who has it now — usually the machine the
		// shell runs on, whose window was only watching until then.
		h.broadcastRole(id)
		h.broadcastSessions()
	}
}

func (h *Hub) handleClose(c *client, id string, epoch uint64, keep bool) {
	s, ok := h.mgr.Get(id)
	if !ok {
		c.fail(protocol.ErrNoSession, "no live session named "+id, id)
		return
	}
	// Closing kills the process for everyone, so it belongs to whoever holds
	// control. A client that only wants to stop looking sends detach.
	if !h.requireControl(c, id, epoch) {
		return
	}
	// A close takes the tab with it unless it says it is 结束: the tab is the
	// view of the process, and closing a tab closes it everywhere. The default
	// is the flag's other half. A client that predates Keep sends the same frame
	// for both acts, and leaving dead tabs on every other screen — which is what
	// this fix exists to end — is the worse guess of the two.
	dismiss := !keep
	// The flag goes in before the kill: the exit can be reaped the moment the
	// process dies, and the goroutine that broadcasts it must find this already
	// set, or a tab close would reach the other clients as an ordinary end.
	if dismiss {
		h.mu.Lock()
		h.dismissed[id] = true
		h.mu.Unlock()
	}
	if err := s.Close(); err != nil && dismiss {
		h.mu.Lock()
		delete(h.dismissed, id)
		h.mu.Unlock()
	}
	diag.Infof("hub", "close session=%s keep=%t dismiss=%t", id, keep, dismiss)
	// The exit that follows is what tells every watcher the shell is gone, and
	// it reaches the killer too: ending a session is not a reason to lose the
	// tab, because the tab is where its final output is read. A closed-by-us
	// acknowledgement would only give the one client that asked a different
	// story from the one everyone else gets. A close that dismisses the tab
	// carries that in the same frame, so the clients that keep their tabs on an
	// ordinary exit drop them for a close.
}

// watchSession flushes output to watchers and finalises the session once its
// process exits. One goroutine per session.
func (h *Hub) watchSession(s *session.Session) {
	for {
		select {
		case <-s.Changes():
			h.flush(s)
		case <-s.StatusChanges():
			// The machine talking about itself, which is the continuous one.
			h.broadcastSessionsSoon()
		case <-s.Exited():
			h.flush(s)
			h.onSessionExit(s)
			return
		}
	}
}

// flush copies whatever each watcher has not seen yet, using their cursor as
// the starting point. Nothing is queued per byte, so a slow client cannot make
// the daemon buffer, and a reconnecting client self-heals in one step.
//
// The bytes are read out of the ring once, from the lowest cursor in the room,
// and every watcher's frames are cut from that one copy: a watcher that has
// caught up gets the same pieces as everyone else, compressed once and shared.
// Reading and compressing per watcher — which is what this used to do, under
// the hub's lock — made a shell with eight viewers cost eight copies and eight
// zlib passes for every chunk its program printed.
//
// Reading and compressing happen outside the lock; the frames are queued under
// it, so they still reach a watcher in the order its cursor says. A watcher
// whose cursor moved while the bytes were being prepared re-attached in that
// window, and that attach already sent it everything up to the ring's end: the
// next signal on the session's change channel carries whatever came after.
func (h *Hub) flush(s *session.Session) {
	h.mu.Lock()
	w := h.watches[s.ID]
	if w == nil {
		h.mu.Unlock()
		return
	}
	targets := w.attached()
	cursors := make([]int64, len(targets))
	deflate := false
	for i, c := range targets {
		cursors[i] = c.cursor(s.ID)
		deflate = deflate || c.deflate.Load()
	}
	h.mu.Unlock()
	if len(targets) == 0 {
		return
	}

	data, from, truncated := s.Ring().ReadFrom(slices.Min(cursors))
	if len(data) == 0 && !truncated {
		return
	}
	pieces := outputPieces(from, data, deflate)

	h.mu.Lock()
	for i, c := range targets {
		if c.cursor(s.ID) != cursors[i] {
			continue
		}
		c.setCursor(s.ID, from+int64(len(data)))
		c.sendPieces(s.ID, pieces, cursors[i], from)
	}
	h.mu.Unlock()
}

// outPiece is one output frame's worth of bytes, cut from a copy every watcher
// of the session shares, with its compressed form beside it.
type outPiece struct {
	from int64  // absolute offset of its first byte
	raw  []byte // at most protocol.MaxOutputChunk
	z    []byte // zlib of raw; nil when it was not asked for or not smaller
}

// outputPieces cuts data into frames no larger than protocol.MaxOutputChunk,
// compressing each one when a watcher asked for it.
//
// The split is not cosmetic. coder/websocket kills a socket whose message is
// over its read limit — 32768 bytes by default — and a peer's limit is not ours
// to assume: a full ring replay is 256 KiB, several times that as one frame,
// and the shutdown it causes reads at the other end as "the machine closed the
// stream" with no bytes delivered. Small frames also let builds from before the
// limits were raised keep working, which matters when a relay is updated before
// every desktop is.
func outputPieces(from int64, data []byte, deflate bool) []outPiece {
	out := make([]outPiece, 0, (len(data)+protocol.MaxOutputChunk-1)/protocol.MaxOutputChunk)
	for len(data) > 0 {
		n := min(len(data), protocol.MaxOutputChunk)
		p := outPiece{from: from, raw: data[:n]}
		if deflate && protocol.WorthCompressing(p.raw) {
			if z, err := protocol.Deflate(p.raw); err == nil && len(z) < len(p.raw) {
				p.z = z
			}
		}
		out = append(out, p)
		from += int64(n)
		data = data[n:]
	}
	return out
}

// sendPieces queues c the frames carrying everything from its own cursor to
// the end of the last piece. cursor is where c stands; from is where the first
// piece begins, which is the ring's oldest byte when c has fallen out of it.
//
// Each piece carries the cursor for the byte just after it, so a client that
// drops mid-replay resumes at the last piece it saw rather than at the start.
// Resync rides only on the first frame, where the screen reset belongs.
func (c *client) sendPieces(sessionID string, pieces []outPiece, cursor, from int64) {
	resync := cursor < from
	if len(pieces) == 0 {
		// A truncation with no bytes after the offset still has to reset the
		// screen: what the client holds is no longer a prefix of the stream.
		if resync {
			c.send(protocol.Msg{T: protocol.STOutput, SessionID: sessionID, Cursor: from, Resync: true})
		}
		return
	}
	deflate := c.deflate.Load()
	for i := range pieces {
		p := &pieces[i]
		end := p.from + int64(len(p.raw))
		if cursor >= end {
			// c is past this piece: it is further ahead than the watcher the
			// bytes were read for, and has these bytes already.
			continue
		}
		m := protocol.Msg{
			T:         protocol.STOutput,
			SessionID: sessionID,
			Cursor:    end,
			Data:      p.raw,
			Resync:    resync,
		}
		switch {
		case cursor > p.from:
			// c is inside this piece: it was behind when the bytes were read,
			// so its first frame is the rest of it and is compressed on its own.
			m.Data = p.raw[cursor-p.from:]
			if deflate && protocol.WorthCompressing(m.Data) {
				if z, err := protocol.Deflate(m.Data); err == nil && len(z) < len(m.Data) {
					m.Data, m.Z = z, true
				}
			}
		case deflate && p.z != nil:
			m.Data, m.Z = p.z, true
		}
		resync = false
		c.send(m)
	}
}

func (h *Hub) onSessionExit(s *session.Session) {
	code := s.ExitCode()
	h.mgr.Forget(s.ID)

	h.mu.Lock()
	w := h.watches[s.ID]
	delete(h.watches, s.ID)
	// The close that asked for the tab to go reads its flag back here, and the
	// entry goes with the session: a later shell reusing the id must not inherit
	// a dismissal nobody asked for.
	dismiss := h.dismissed[s.ID]
	delete(h.dismissed, s.ID)
	// The shell is gone, so its id is no longer announced: a later session made
	// under the same id waits for its own create answer like any other.
	delete(h.announced, s.ID)
	var targets []*client
	if w != nil {
		targets = w.attached()
	}
	h.mu.Unlock()

	msg := protocol.Msg{T: protocol.STExit, SessionID: s.ID, ExitCode: code, Dismiss: dismiss}
	for _, c := range targets {
		c.send(msg)
	}
	h.broadcastSessions()
}

// removeClient detaches a departing client from every session it was watching.
// None of those sessions are closed. A departing controller's lease is
// released and the epoch bumped, so the clients still watching learn in the
// same frame that the shell is free to claim.
func (h *Hub) removeClient(c *client) {
	h.mu.Lock()
	delete(h.clients, c)
	type freed struct {
		id    string
		epoch uint64
	}
	var freedList []freed
	for id, w := range h.watches {
		hadController := w.controller == c
		wasViewer := w.hasViewer(c)
		if hadController {
			now := time.Now()
			w.drop(now)

			// The departing client is still in the viewer list, so it must come
			// out before the role frames are built: a closed connection is not
			// sent anything, and the machine's own window — which may have just
			// been given the lease — must not be listed twice. It must come out
			// before the lease is given away for the same reason: the machine's
			// own window owns a lease, and giving it back to a connection that
			// has just gone would leave the shell controlled by nobody on
			// screen.
			w.removeViewer(c)
			w.giveAway(now, h.idle)
			freedList = append(freedList, freed{id: id, epoch: w.epoch})
		}
		if wasViewer {
			w.removeViewer(c)
		}
	}
	h.mu.Unlock()

	c.close("connection closed")
	for _, f := range freedList {
		h.broadcastRole(f.id)
	}
	if len(freedList) > 0 {
		h.broadcastSessions()
	}
}

// broadcastSessions pushes the full list to everyone. It is sent on every
// change rather than diffed: the list is small, and a client that receives it
// wholesale cannot drift out of order with the host.
// SessionsQuiet is the longest a client waits for a session list that a status
// change prompted. The first change in a quiet moment goes out at once, so a
// client that has just asked for a shell sees it arrive; everything that changes
// inside the window that follows is answered by one send at the end of it.
// Twenty agents reporting progress once a second become four lists a second
// rather than twenty, and the rows are no less current than the reports behind
// them.
//
// It is exported because it is a promise about the wire, not an implementation
// detail: a client that decides a row has "settled" — a test, or a rule about
// when to stop watching — has to outwait this, or it will call a name final a
// moment before the frame that changes it.
const SessionsQuiet = 250 * time.Millisecond

// broadcastSessions tells every client what the machine is running, collapsing
// a burst of changes into one send.
// broadcastSessions tells every client what the machine is running, now. It is
// what a client's own command answers with — a rename, a claim, a close — where
// the thing the person just did has to come back to them.
func (h *Hub) broadcastSessions() {
	h.mu.Lock()
	if h.sessionsTimer != nil {
		// A list is already scheduled for the end of a quiet window. This change
		// goes out ahead of it, so the scheduled one has nothing left to say.
		h.sessionsTimer.Stop()
		h.sessionsTimer = nil
	}
	h.sessionsAt = time.Now()
	h.mu.Unlock()
	h.sendSessions()
}

// broadcastSessionsSoon is for what the machine says about itself rather than
// what a person asked for: a report, a directory, a foreground program. Those
// arrive continuously — a fleet of agents reports progress once a second — and
// each one used to hand every client a full list. The first change in a quiet
// moment still goes out at once; the rest of the burst is answered by one send
// at the end of it.
//
// The distinction matters: coalescing a *command* would leave a rename's echo
// up to a window late, which is a person watching their own keystroke do
// nothing.
func (h *Hub) broadcastSessionsSoon() {
	h.mu.Lock()
	if h.sessionsTimer != nil {
		// A send is already scheduled: it will carry this change too.
		h.mu.Unlock()
		return
	}
	if wait := SessionsQuiet - time.Since(h.sessionsAt); wait > 0 {
		h.sessionsTimer = time.AfterFunc(wait, func() {
			h.mu.Lock()
			h.sessionsTimer = nil
			h.sessionsAt = time.Now()
			h.mu.Unlock()
			h.sendSessions()
		})
		h.mu.Unlock()
		return
	}
	h.sessionsAt = time.Now()
	h.mu.Unlock()
	h.sendSessions()
}

// sendSessions builds one list and hands it to every connected client.
func (h *Hub) sendSessions() {
	sessions := h.listSummaries()
	h.mu.Lock()
	cs := make([]*client, 0, len(h.clients))
	for c := range h.clients {
		cs = append(cs, c)
	}
	h.mu.Unlock()

	msg := protocol.Msg{T: protocol.STSessions, Sessions: sessions}
	for _, c := range cs {
		c.send(msg)
	}
}

func (h *Hub) listSummaries() []protocol.Summary {
	h.mu.Lock()
	sessions := h.mgr.List()
	out := make([]protocol.Summary, 0, len(sessions))
	for _, s := range sessions {
		if !h.announced[s.ID] {
			// A create in flight: the shell exists, and the client that asked
			// for it has not been told which one it got. A list naming it here
			// would be mounted beside the tab that is still waiting.
			continue
		}
		out = append(out, h.summaryLocked(s))
	}
	recovered := h.mgr.Restored()
	h.mu.Unlock()

	// The shells a restart took come after the live ones: a recoverable row is an
	// offer, not a peer of a running shell, and putting them last keeps the live
	// rows in the order every client already agrees on.
	for _, r := range recovered {
		out = append(out, restoredSummary(r))
	}
	// Record where these shells stand, outside the hub's lock: this reaches a
	// file, and no client's list should wait on a disk.
	h.mgr.Touch(out)
	return out
}

// restoredSummary renders a record as a row: a shell that is not running, with
// the shape it had, marked so a client can offer to open it again under the
// same id.
func restoredSummary(r session.Record) protocol.Summary {
	return protocol.Summary{
		SessionID:   r.ID,
		Cwd:         r.Cwd,
		Title:       r.Title,
		Shell:       r.Shell,
		Cols:        r.Cols,
		Rows:        r.Rows,
		Alive:       false,
		Recoverable: true,
		CreatedAt:   r.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
}

// announce lets session lists name a session: its create answer is on the wire,
// so the client that asked for it can no longer mistake the list for a shell it
// did not open.
func (h *Hub) announce(id string) {
	h.mu.Lock()
	if h.announced == nil {
		h.announced = map[string]bool{}
	}
	h.announced[id] = true
	h.mu.Unlock()
}

func (h *Hub) summaryLocked(s *session.Session) protocol.Summary {
	sum := s.Summary()
	if w := h.watches[s.ID]; w != nil {
		sum.Controller = w.controllerID()
		for _, v := range w.viewers {
			sum.Viewers = append(sum.Viewers, v.id)
		}
	}
	return sum
}

func (h *Hub) newSessionID() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextSeq++
	return fmt.Sprintf("s%d", h.nextSeq)
}

// ---- watch helpers (callers hold h.mu) ----

func (w *watch) hasViewer(c *client) bool {
	for _, v := range w.viewers {
		if v == c {
			return true
		}
	}
	return false
}

func (w *watch) removeViewer(c *client) {
	out := w.viewers[:0]
	for _, v := range w.viewers {
		if v != c {
			out = append(out, v)
		}
	}
	w.viewers = out
}

// attached is the controller followed by the viewers.
func (w *watch) attached() []*client {
	out := make([]*client, 0, len(w.viewers)+1)
	if w.controller != nil {
		out = append(out, w.controller)
	}
	return append(out, w.viewers...)
}

func (w *watch) others(c *client) []*client {
	var out []*client
	for _, x := range w.attached() {
		if x != c {
			out = append(out, x)
		}
	}
	return out
}

func (w *watch) roleOf(c *client) string {
	if w.controller == c {
		return protocol.RoleController
	}
	return protocol.RoleViewer
}

func (w *watch) controllerID() string {
	if w.controller == nil {
		return ""
	}
	return w.controller.id
}

func roleMsg(id, role, controller string, epoch uint64) protocol.Msg {
	return protocol.Msg{
		T:          protocol.STRole,
		SessionID:  id,
		Role:       role,
		Controller: controller,
		Epoch:      epoch,
	}
}
