package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CarlOpenLab/beacon/internal/diag"
	"github.com/CarlOpenLab/beacon/internal/protocol"
	"github.com/CarlOpenLab/beacon/internal/status"
)

var (
	// ErrClosed is returned when a session's process is already gone.
	ErrClosed = errors.New("session: closed")
	// ErrBadSize is returned for a resize that would hand the PTY a zero or
	// negative dimension. Zero is not a valid terminal size; programs like vim
	// and htop read it as "the window disappeared" and repaint badly on the
	// way back. See PLAN.md section 2.
	ErrBadSize = errors.New("session: cols and rows must be positive")
)

// ringCapacity bounds the per-session scrollback kept for reconnecting
// clients and for TUI applications that repaint the whole screen.
//
// A megabyte rather than a quarter of one: a phone that slept through a build
// log, or a laptop that closed its lid while an agent worked, otherwise comes
// back to a replay whose first bytes are the middle of a line. The memory is
// per live session and bounded, and the hub still sends it in 16 KiB frames,
// so no single message grows with it.
const ringCapacity = 1 << 20

// Session owns one PTY process and the output history a client can rewind
// into. It has no notion of clients: attach/detach lives in the hub, so a
// session outlives every view of it.
type Session struct {
	ID        string
	CreatedAt time.Time

	ring    *Ring
	changes chan struct{} // coalesced "there is new output" nudge
	exited  chan struct{} // closed once the process is reaped
	// st follows what the session is doing, and statusChanges carries its
	// changes to whoever broadcasts them.
	st            *status.Tracker
	statusChanges chan struct{}

	mu      sync.Mutex
	pty     ptyProcess
	ptyOnce sync.Once
	// fdMu serialises the PTY's raw descriptor against its close. Reading and
	// writing the *os.File are safe under a concurrent Close, but asking for
	// its Fd() while another goroutine sets Sysfd to -1 is a data race in the
	// runtime's poller: the foreground poll does that once a second, and the
	// last second of a shell must not be a race.
	fdMu     sync.Mutex
	cols     int
	rows     int
	title    string
	shell    string
	cwd      string
	pid      int
	alive    bool
	exitCode int
	// endedAt is when the process was reaped, so a client can freeze the run
	// time it shows instead of letting it grow past the shell's life.
	endedAt time.Time
	// branch is the checkout HEAD names for cwd. repo and gitDir are the
	// repository it was found in, kept so the foreground poll can re-read HEAD
	// without walking the tree again; branchCwd is the directory the cached
	// answer was resolved for, so a shell that cd's out is looked up afresh.
	branch    string
	repo      string
	gitDir    string
	branchCwd string
}

// Start launches shell behind a fresh PTY of the given size.
func Start(id string, cols, rows int, cwd, shell string) (*Session, error) {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	path, args := shellCommand(shell)
	dir := startDir(cwd)
	// A directory that was chosen and has since gone — a finished agent's
	// worktree, a deleted scratch directory — cannot be a shell's working
	// directory: the PTY's chdir fails before the shell exists, and the client
	// that asked for it can only report a terminal that never arrives. There is
	// no shell to be had in a directory that is not there, so it opens at home
	// instead, and the log names the directory that was replaced.
	if cwd != "" && !dirUsable(dir) {
		fallback := startDir("")
		diag.Warnf("session", "cwd %q is gone; opening in %q", dir, fallback)
		dir = fallback
		if dir != "" && !dirUsable(dir) {
			dir = ""
		}
	}
	spec := ptySpec{
		path: path,
		args: args,
		env:  shellEnv(),
		dir:  dir,
	}
	pty, err := startPTY(spec, cols, rows)
	if err != nil {
		return nil, fmt.Errorf("start pty: %w", err)
	}
	if dir == "" {
		// No home directory to open in: the shell landed wherever this process
		// is, which is what the summary then reports.
		dir, _ = os.Getwd()
	}
	s := &Session{
		ID:            id,
		CreatedAt:     time.Now(),
		ring:          NewRing(ringCapacity),
		changes:       make(chan struct{}, 1),
		exited:        make(chan struct{}),
		statusChanges: make(chan struct{}, 1),
		pty:           pty,
		cols:          cols,
		rows:          rows,
		cwd:           dir,
		pid:           pty.PID(),
		alive:         true,
		shell:         path,
	}
	s.st = status.New(s.notifyStatus)
	// A program may ask its terminal which states it supports (OSC 7501;?).
	// This process is the terminal, so the answer goes back down the PTY; it
	// contains nothing from any report, which is the only thing written back.
	s.st.SetReply(func(reply string) {
		_, _ = s.pty.Write([]byte(reply))
	})
	// The first summary already names the branch: a row that waits for the
	// foreground poll to fill its second line would flash its absence.
	s.checkBranch()
	go s.pump()
	go s.pollForeground()
	go s.wait()
	return s, nil
}

// startDir is where a new shell opens when the client did not say where: this
// machine's home directory. The process's own working directory is not a place
// anyone chose — the desktop app is started by the window server, where it is
// the root of the filesystem — and a terminal that opens at / is a terminal to
// leave again. A client that did say where keeps its answer, and a machine with
// no home directory keeps the old behaviour.
func startDir(cwd string) string {
	if cwd != "" {
		return cwd
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// dirUsable reports whether dir can be a session's working directory. A path
// that exists but is not a directory fails chdir just the same as one that does
// not exist at all.
func dirUsable(dir string) bool {
	st, err := os.Stat(dir)
	return err == nil && st.IsDir()
}

// StatusChanges is signalled whenever what the session is doing changes.
func (s *Session) StatusChanges() <-chan struct{} { return s.statusChanges }

// pollForeground asks what is running in the pane and which directory the shell
// stands in now, and tells the status tracker when either changes: the chip and
// the live path on a card's header follow along.
func (s *Session) pollForeground() {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-s.exited:
			return
		case <-tick.C:
			if s.st != nil {
				s.st.SetProcess(s.Foreground())
			}
			s.checkLiveCwd()
		}
	}
}

// checkLiveCwd updates s.cwd if the shell has moved to another directory, and
// notifies the status channel so the hub broadcasts the new path to all clients.
// The branch follows the directory: it is re-read on every poll so a checkout
// switched in place shows up too.
func (s *Session) checkLiveCwd() {
	live := s.LiveCwd()
	if live != "" {
		s.mu.Lock()
		changed := false
		if !sameDir(live, s.cwd) {
			s.cwd = live
			changed = true
		}
		s.mu.Unlock()
		if changed {
			s.notifyStatus()
		}
	}
	s.checkBranch()
}

// checkBranch keeps s.branch in step with the checkout above the shell's
// directory. The repository is found once per directory; after that one small
// HEAD read per poll is enough to see a branch switch.
func (s *Session) checkBranch() {
	s.mu.Lock()
	dir := s.cwd
	repo, gitDir := s.repo, s.gitDir
	resolvedFor := s.branchCwd
	s.mu.Unlock()
	if dir == "" {
		return
	}

	branch := ""
	switch {
	case repo != "" && dirWithin(repo, dir):
		branch = readHead(gitDir)
	case resolvedFor == dir:
		// This directory was already looked at and holds no repository.
		// Looking again every half second would only walk the same tree.
		return
	default:
		repo, gitDir = resolveRepo(dir)
		if repo != "" {
			branch = readHead(gitDir)
		}
	}

	s.mu.Lock()
	changed := s.branch != branch
	s.branch = branch
	s.repo, s.gitDir, s.branchCwd = repo, gitDir, dir
	s.mu.Unlock()
	if changed {
		s.notifyStatus()
	}
}

// dirWithin reports whether dir is root or below it.
func dirWithin(root, dir string) bool {
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

// sameDir reports whether a and b name the same directory, accounting for symlinks
// such as macOS's /var -> /private/var and /tmp -> /private/tmp.
func sameDir(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	fiA, errA := os.Stat(a)
	fiB, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(fiA, fiB)
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA == nil && errB == nil {
		return ra == rb
	}
	return false
}

// Foreground is the program in the foreground of the pane, or "" when the
// platform cannot say.
func (s *Session) Foreground() string {
	s.mu.Lock()
	pty, alive := s.pty, s.alive
	s.mu.Unlock()
	if !alive || pty == nil {
		return ""
	}
	s.fdMu.Lock()
	defer s.fdMu.Unlock()
	name, _ := pty.Foreground()
	return name
}

func (s *Session) notifyStatus() {
	select {
	case s.statusChanges <- struct{}{}:
	default:
	}
}

// Snapshot is what the session is doing now.
func (s *Session) Snapshot() status.Snapshot {
	if s.st == nil {
		return status.Snapshot{State: status.Idle, Progress: -1}
	}
	return s.st.Snapshot()
}

// Viewed marks the session read, which a client attaching to it does.
func (s *Session) Viewed() {
	if s.st != nil {
		s.st.Viewed()
	}
}

// Changes is signalled whenever new output lands in the ring. Signals are
// coalesced: a reader that wakes up reads everything up to the current end of
// the stream, so a dropped signal costs nothing.
func (s *Session) Changes() <-chan struct{} { return s.changes }

// Exited is closed once the process has been reaped and its exit code stored.
// Reading the ring after this is safe and final.
func (s *Session) Exited() <-chan struct{} { return s.exited }

// Ring exposes the output history.
func (s *Session) Ring() *Ring { return s.ring }

func (s *Session) Alive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.alive
}

func (s *Session) ExitCode() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exitCode
}

func (s *Session) Size() (cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cols, s.rows
}

func (s *Session) PID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pid
}

func (s *Session) SetTitle(title string) {
	s.mu.Lock()
	s.title = title
	s.mu.Unlock()
}

// LiveCwd is the directory the shell stands in now, which is not the directory
// it was started in: a shell that has been cd'd elsewhere since is in that
// other place, and a client opening a second shell beside it wants that place.
//
// The kernel is asked first, because it is the shell's own account of where it
// stands and needs no cooperation. Where the platform cannot read a process's
// directory, the shell's OSC 7 report is what is left — a shell that narrates
// its prompt knows where it is even when the machine cannot look. It falls back
// to the directory the session was started in when there is neither, and to ""
// when there is nothing at all.
func (s *Session) LiveCwd() string {
	s.mu.Lock()
	pid, started, st := s.pid, s.cwd, s.st
	s.mu.Unlock()
	if pid > 0 {
		if live := liveCwd(pid); live != "" {
			return live
		}
	}
	if st != nil {
		if said := st.Snapshot().Cwd; said != "" && dirUsable(said) {
			return said
		}
	}
	return started
}

// Summary renders the session into one row of the client-facing list.
func (s *Session) Summary() protocol.Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	title := s.title
	// The directory is asked for here, per row: a row that says where a shell
	// stands has to be right when it is read, because a split opened from that
	// row continues in that directory. It is a syscall of a couple of
	// microseconds — readlink on Linux, proc_pidinfo on macOS — and the list is
	// built a handful of times a second rather than per byte of output, so it is
	// not the hot path it looks like. The count of those builds is what
	// broadcastSessions collapses; this stays.
	if s.alive && s.pid > 0 {
		if live := liveCwd(s.pid); live != "" && !sameDir(live, s.cwd) {
			s.cwd = live
		}
	}
	sum := protocol.Summary{
		SessionID: s.ID,
		PID:       s.pid,
		Cwd:       s.cwd,
		Title:     title,
		Shell:     s.shell,
		Cols:      s.cols,
		Rows:      s.rows,
		Alive:     s.alive,
		Cursor:    s.ring.End(),
		CreatedAt: s.CreatedAt.UTC().Format(time.RFC3339Nano),
		Branch:    s.branch,
	}
	if !s.endedAt.IsZero() {
		sum.EndedAt = s.endedAt.UTC().Format(time.RFC3339Nano)
	}
	if s.st != nil {
		snap := s.st.Snapshot()
		if title == "" {
			sum.Title = snap.Title
		}
		sum.Status = string(snap.State)
		sum.Unread = snap.Unread
		sum.Message = snap.Message
		sum.Kind = snap.Kind
		sum.App = snap.App
		sum.Progress = snap.Progress
		sum.Process = snap.Process
		sum.ExitCode = snap.ExitCode
		sum.HasExit = snap.HasExit
		if !snap.Since.IsZero() {
			sum.Since = snap.Since.UnixMilli()
		}
	}
	return sum
}

// Write feeds bytes to the process's stdin.
func (s *Session) Write(p []byte) error {
	s.mu.Lock()
	pty, alive := s.pty, s.alive
	s.mu.Unlock()
	if !alive {
		return ErrClosed
	}
	if s.st != nil && len(p) > 0 {
		s.st.Typed()
	}
	_, err := pty.Write(p)
	return err
}

// Resize changes the PTY window. The size is recorded even if the kernel call
// fails, so the reported size stays the size clients asked for.
func (s *Session) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return ErrBadSize
	}
	s.mu.Lock()
	if !s.alive {
		s.mu.Unlock()
		return ErrClosed
	}
	s.cols, s.rows = cols, rows
	pty := s.pty
	s.mu.Unlock()
	return pty.Resize(cols, rows)
}

// Close kills the process and its children. The session is forgotten by the
// manager once wait() reaps it.
func (s *Session) Close() error {
	s.mu.Lock()
	pid, alive := s.pid, s.alive
	s.mu.Unlock()
	if alive {
		_ = killProcess(pid)
	}
	return s.closePTY()
}

// closePTY releases the PTY exactly once, whichever of the two owners gets
// there first: wait() after the process exits on its own, or Close() when the
// session is shut down. Closing it twice is not a harmless second error — on
// Windows one Close() call releases six HANDLEs, and the runtime may have
// handed a reused value to someone else in the meantime, which turns a double
// close into corruption rather than an error.
func (s *Session) closePTY() error {
	s.fdMu.Lock()
	defer s.fdMu.Unlock()
	var err error
	s.ptyOnce.Do(func() { err = s.pty.Close() })
	return err
}

func (s *Session) pump() {
	buf := make([]byte, 32*1024)
	for {
		n, err := s.pty.Read(buf)
		if n > 0 {
			s.ring.Write(buf[:n])
			if s.st != nil {
				s.st.Observe(buf[:n])
			}
			s.notify()
		}
		if err != nil {
			return
		}
	}
}

func (s *Session) notify() {
	select {
	case s.changes <- struct{}{}:
	default:
	}
}

func (s *Session) wait() {
	code, err := s.pty.Wait()
	if err != nil {
		code = -1
	}
	s.mu.Lock()
	s.exitCode = code
	s.alive = false
	s.endedAt = time.Now()
	s.mu.Unlock()
	if s.st != nil {
		s.st.Exited()
		s.notifyStatus()
	}
	_ = s.closePTY()
	close(s.exited)
}
