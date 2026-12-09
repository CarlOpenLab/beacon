// Package status tells what a session is doing, from what its output says and
// from what the program in it reports.
//
// A terminal here is a byte pipe, not an emulator: there is no screen to read.
// So the signals are the ones a pipe still carries — the OSC reports a program
// writes (7501 for its own state, 9 for a notification), the standard shell
// integration (133 for the life of a command, 7 for the directory, 9;4 for a
// progress bar), the terminal's title, the bell, and how recently output
// arrived at all. That is enough to answer the question a fleet has to answer:
// which of these shells is working, and which one is waiting for me.
//
// The two kinds of report are not redundant. 7501 is what a program says about
// itself, and it is the only one that can say "I am waiting for permission".
// 133 is what the shell in front of it says about the command it is running,
// and every shell worth integrating already writes it — so a machine reads
// "did the last command finish, and did it fail" without asking the program to
// cooperate at all.
package status

import (
	"bytes"
	"encoding/base64"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// State is what a session is doing.
type State string

const (
	// Idle is nothing happening: the shell is at its prompt.
	Idle State = "idle"
	// Working is a program busy: an agent thinking, a command running.
	Working State = "working"
	// Waiting is a program that cannot go on without the user: a permission
	// prompt, a question.
	Waiting State = "waiting"
	// Error is a program that reported it failed.
	Error State = "error"
	// Exited is a shell whose process ended.
	Exited State = "exited"
)

// Snapshot is a session's state at one moment, as the protocol carries it.
type Snapshot struct {
	State   State
	Unread  bool
	Message string
	Kind    string // permission, question, auth
	// App is the stable program identifier the winning record belongs to,
	// inherited from its nearest ancestor that named one. It is not a label.
	App      string
	Progress int // 0-100, -1 for none
	Since    time.Time
	// Process is the program in the foreground of the PTY: "zsh" at a prompt,
	// "claude" while an agent runs. It is "" when the platform cannot say.
	Process string
	// Title is the name the program gave the terminal with OSC 0/2, with the
	// spinner a busy program puts in front of it taken off. It is "" when the
	// program has not named the terminal, or has cleared the name again.
	Title string
	// Cwd is the directory the shell reported with OSC 7. It is "" when the
	// shell has not said — the machine can usually read a process's directory
	// itself, and this is what it falls back on when it cannot.
	Cwd string
	// ExitCode is the code the last command finished with, from the shell's
	// OSC 133;D, and HasExit says whether a shell integration reported one at
	// all. The two are separate because zero means "succeeded", not "nobody
	// said": a row can say "exit 1" about a failure it watched for itself.
	ExitCode int
	HasExit  bool
}

// phase is where the shell's command lifecycle stands, as OSC 133 describes
// it. It is the one signal that needs no cooperation from the program being
// run, which is what makes it the floor the other signals sit on.
type phase int

const (
	// phaseNone is a shell that does not report: the state falls back to what a
	// byte pipe can tell — reports, bells, spinners and output.
	phaseNone phase = iota
	// phasePrompt is a shell waiting for a command: 133;A and 133;B.
	phasePrompt
	// phaseCommand is a command running: 133;C, the point where the shell hands
	// the terminal to the program.
	phaseCommand
	// phaseFinished is a command that ended: 133;D, with the code it ended with.
	phaseFinished
)

// report is what a program said about itself, with OSC 7501.
type report struct {
	state    State
	done     bool
	kind     string
	message  string
	progress int
	title    string
	// app is the stable program identifier a report carries ("cargo",
	// "terraform", "claude-code"). It is not a label; title is.
	app string
	at  time.Time
}

// Tracker follows one session's output, and the state that output implies.
type Tracker struct {
	// onChange is called when the snapshot changes, from whichever goroutine
	// noticed. It is the daemon's cue to tell its clients.
	onChange func()

	mu   sync.Mutex
	scan scanner
	// records are the terminal's program records, one per 7501 id. The root
	// record is "". Each report replaces its record completely; a child takes
	// its app from the nearest ancestor that has one.
	records map[string]report
	// seqs is the update order of the records, for the cap: wall-clock times
	// can tie or go backwards, and the oldest must be the one that was written
	// first.
	seqs map[string]uint64
	seq  uint64
	// has7501 stops OSC 9;4 from being mapped onto the root record once a
	// program has spoken the richer protocol: a mapped bar would wipe the
	// kind and message a real report put there.
	has7501 bool
	// reply writes the feature-detection answer back to the PTY, when the
	// session has a writer for it.
	reply   func(string)
	title   string
	bell    bool
	process string
	lastOut time.Time
	unread  bool
	state   State
	since   time.Time
	// phase is where the shell says its command lifecycle stands (OSC 133).
	phase phase
	// exit and hasExit are the code the last command finished with.
	exit    int
	hasExit bool
	// cwd is the directory the shell reported with OSC 7.
	cwd string
	// oscProgress is the bar a program drew with OSC 9;4, -1 when none.
	oscProgress int
	// timer is the wakeup that turns a burst of output back into idle without
	// another byte arriving.
	timer *time.Timer
	// seen is the last snapshot handed out, for "did it change".
	seen Snapshot
}

// WorkingWindow is how long output counts as "still working": a program that
// has said nothing for this long is at its prompt again. Short enough that a
// finished command's row goes quiet while a person is still reading it, long
// enough that a command that pauses between lines does not blink.
const WorkingWindow = 1200 * time.Millisecond

// New makes a tracker. onChange may be nil.
func New(onChange func()) *Tracker {
	return &Tracker{
		onChange: onChange, records: map[string]report{}, seqs: map[string]uint64{},
		oscProgress: -1, state: Idle, since: time.Now(),
	}
}

// featureReply is what a terminal that supports OSC 7501 answers a program's
// `?` query with. It contains nothing from any report: the only bytes a
// terminal ever writes back are this fixed list.
const featureReply = "\x1b]7501;?:states=idle,working,done,blocked,error:kinds=permission,question,auth\x1b\\"

// SetReply installs where a feature-detection answer goes. The session points
// this at its PTY: the program asked its terminal, and this process is it.
func (t *Tracker) SetReply(fn func(string)) {
	t.mu.Lock()
	t.reply = fn
	t.mu.Unlock()
}

// Observe feeds output to the tracker.
func (t *Tracker) Observe(p []byte) {
	if len(p) == 0 {
		return
	}
	t.mu.Lock()
	var bell, hasTitle bool
	var title string
	var next phase
	var hasPhase, finished, hasCode bool
	var code int
	var cwd string
	var hasCwd bool
	var oscProgress int
	var hasProgress bool
	var replies []string
	t.scan.scan(p, func(ev event) {
		switch ev.kind {
		case evReport:
			t.applyReportLocked(ev.id, ev.report, ev.clear, time.Now())
		case evQuery:
			replies = append(replies, featureReply)
		case evBell:
			bell = true
		case evTitle:
			// An empty title is an answer too: a program clears the name it set
			// by writing an empty one, and the shell goes back to its fallback.
			title, hasTitle = ev.text, true
		case evPrompt, evCommand, evFinished:
			next, hasPhase = ev.phase, true
			if ev.kind == evFinished {
				finished, code, hasCode = true, ev.code, ev.hasCode
			}
		case evCwd:
			cwd, hasCwd = ev.text, true
		case evProgress:
			oscProgress, hasProgress = ev.progress, true
		}
	})
	if hasTitle {
		t.title = title
	}
	if hasCwd {
		t.cwd = cwd
	}
	if hasProgress && !t.has7501 {
		// OSC 9;4 is mapped onto the root record only until a program speaks
		// 7501: a mapped bar would replace the kind and message a real report
		// put there, because each report replaces its record completely.
		t.oscProgress = oscProgress
	}
	if hasPhase {
		t.phase = next
		if next == phaseCommand {
			// A new command began, so the code of the last one is no longer the
			// answer to "what just happened".
			t.hasExit = false
		}
		if finished {
			t.exit, t.hasExit = code, hasCode
			// The command the program was running has ended, so the records that
			// said it was busy or waiting belonged to a process that is gone.
			// done and error survive, which is how a finished agent is still
			// there to be looked at.
			t.dropTransientLocked()
			// A failing command is the one finish worth interrupting a person
			// for. A successful one is the row settling back to idle.
			if hasCode && code != 0 {
				t.unread = true
			}
		}
		if next == phasePrompt {
			// A prompt is proof the program that was working or waiting is gone:
			// a shell does not draw one while a program holds the terminal.
			t.dropTransientLocked()
		}
	}
	if bell {
		t.bell = true
	}
	t.lastOut = time.Now()
	was := t.state
	t.recomputeLocked()
	if t.state != was {
		t.since = time.Now()
	}
	reply := t.reply
	t.mu.Unlock()
	for _, r := range replies {
		if reply != nil {
			reply(r)
		}
	}
	t.emit()
}

// applyReportLocked applies one 7501 report to its record. A report replaces
// its record completely, so a key it omits is gone afterwards; clear removes
// the record and every record beneath it.
func (t *Tracker) applyReportLocked(id string, rep report, clear bool, now time.Time) {
	t.has7501 = true
	t.oscProgress = -1
	if clear {
		t.clearRecordLocked(id)
		return
	}
	rep.at = now
	t.records[id] = rep
	t.seq++
	t.seqs[id] = t.seq
	if len(t.records) > maxRecords {
		t.evictOldestLocked()
	}
	if rep.state == Waiting || rep.state == Error || rep.done {
		t.unread = true
	}
	if id == "" && rep.state == Idle {
		t.bell = false
	}
}

// clearRecordLocked removes one record and its descendants, or every record
// when the id is the root.
func (t *Tracker) clearRecordLocked(id string) {
	if id == "" {
		t.records = map[string]report{}
		t.seqs = map[string]uint64{}
		return
	}
	delete(t.records, id)
	delete(t.seqs, id)
	prefix := id + "/"
	for key := range t.records {
		if strings.HasPrefix(key, prefix) {
			delete(t.records, key)
			delete(t.seqs, key)
		}
	}
}

// dropTransientLocked removes the records that belong to a program that is no
// longer running: working and blocked. done and error stay for the user.
func (t *Tracker) dropTransientLocked() {
	for id, rep := range t.records {
		if rep.state == Working || rep.state == Waiting {
			delete(t.records, id)
			delete(t.seqs, id)
		}
	}
}

// evictOldestLocked makes room under the record cap by removing the record
// that was updated least recently.
func (t *Tracker) evictOldestLocked() {
	oldest := ""
	var seq uint64
	for id := range t.records {
		if oldest == "" || t.seqs[id] < seq {
			oldest, seq = id, t.seqs[id]
		}
	}
	delete(t.records, oldest)
	delete(t.seqs, oldest)
}

// winnerLocked picks the record a row should show: the one that most needs the
// person, and among equals the one updated last. A worker blocked on a
// permission outranks the root's idle prompt; a finished root does not hide a
// child that is still working.
func (t *Tracker) winnerLocked() (string, report, bool) {
	best := -1
	var bestID string
	var bestRep report
	for id, rep := range t.records {
		rank := rankOf(rep)
		if rank < 0 {
			continue
		}
		if rank > best || rank == best && rep.at.After(bestRep.at) {
			best, bestID, bestRep = rank, id, rep
		}
	}
	return bestID, bestRep, best >= 0
}

func rankOf(rep report) int {
	switch {
	case rep.state == Waiting:
		return 4
	case rep.state == Error:
		return 3
	case rep.state == Working:
		return 2
	case rep.done:
		return 1
	case rep.state == Idle:
		return 0
	}
	return -1
}

// appForLocked is the app a record belongs to, inherited from the nearest
// ancestor that has one. app is a grouping key, not a label.
func (t *Tracker) appForLocked(id string) string {
	for {
		if rep, ok := t.records[id]; ok && rep.app != "" {
			return rep.app
		}
		if id == "" {
			return ""
		}
		i := strings.LastIndexByte(id, '/')
		if i < 0 {
			id = ""
		} else {
			id = id[:i]
		}
	}
}

// Typed is called when the user types into the session: whatever was waiting
// is being answered, so the row is not waiting any more, and it is read.
func (t *Tracker) Typed() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.unread = false
	t.bell = false
	if id, rep, ok := t.winnerLocked(); ok && (rep.state == Waiting || rep.state == Error || rep.done) {
		// Typing answers the record that was waiting, not every worker the
		// program reported: a child blocked on a permission is still blocked
		// because this keystroke went to the root.
		t.clearRecordLocked(id)
		t.state = Working
		t.since = time.Now()
	}
	// Typing answers the last command too: a shell that reported one finished
	// is being given its next instruction, so the row stops being red where the
	// typing is. A command still running (phaseCommand) is not answered by
	// typing into it — an agent reading stdin is still working.
	if t.phase == phaseFinished {
		t.phase = phasePrompt
	}
	t.recomputeLocked()
}

// SetProcess records the program in the foreground, which the session polls out
// of the kernel. A change is worth a frame: it is the chip a person reads.
func (t *Tracker) SetProcess(name string) {
	t.mu.Lock()
	changed := t.process != name
	t.process = name
	t.mu.Unlock()
	if changed {
		t.emit()
	}
}

// Viewed marks the session read: a client is looking at it.
func (t *Tracker) Viewed() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.unread = false
}

// Exited records that the shell's process is gone.
func (t *Tracker) Exited() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state == Exited {
		return
	}
	t.state = Exited
	t.since = time.Now()
	// The programs that said they were working or waiting ended with the shell.
	// done and error stay: they are the record the person still has to read.
	t.dropTransientLocked()
}

// Snapshot returns the current state.
func (t *Tracker) Snapshot() Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.snapshotLocked()
}

func (t *Tracker) snapshotLocked() Snapshot {
	s := Snapshot{State: t.state, Unread: t.unread, Progress: -1, Since: t.since,
		Process: t.process, Title: displayTitle(t.title), Cwd: t.cwd,
		ExitCode: t.exit, HasExit: t.hasExit}
	if id, rep, ok := t.winnerLocked(); ok {
		s.Message = sanitize(rep.message)
		s.Kind = rep.kind
		s.App = t.appForLocked(id)
		if s.Title == "" && rep.title != "" {
			// The record's label names the row when the program has not named
			// its terminal: a root record's title is normally the window title,
			// and this is the fallback for a program that only speaks 7501.
			s.Title = displayTitle(rep.title)
		}
		if rep.progress >= 0 {
			s.Progress = rep.progress
		}
	}
	// A bar drawn with OSC 9;4 answers only until a 7501 report arrives: after
	// that the program's own account is the one that is true, and a mapped bar
	// would wipe the kind and message it put on the record.
	if s.Progress < 0 && t.oscProgress >= 0 && !t.has7501 {
		s.Progress = t.oscProgress
	}
	if s.State == Exited {
		s.Progress = -1
	}
	return s
}

// recomputeLocked decides the state from the signals, in the order they can be
// trusted: what a program said, then the bell it rang, then a title that shows
// a spinner, then output that is still arriving.
func (t *Tracker) recomputeLocked() {
	if t.state == Exited {
		return
	}
	// A program that reported its own state is believed until it goes quiet in
	// a way the report cannot explain: done and error stay for the user. With
	// several records, the one that most needs the person is the one the row
	// shows.
	_, rep, has := t.winnerLocked()
	if has && rep.done && rep.state == Idle {
		// "done" is a state of its own: the work finished and the user has not
		// looked, so the shell is idle but says so with a check, not with output
		// that happened to arrive with the report.
		t.state = Idle
		return
	}
	if has {
		switch rep.state {
		case Waiting, Error:
			t.state = rep.state
			return
		case Working:
			if time.Since(rep.at) < 30*time.Second {
				t.state = Working
				t.scheduleLocked()
				return
			}
		}
	}
	if t.bell {
		t.state = Waiting
		return
	}
	// Shell integration's "a command is running" is a fact, not a guess, and it
	// comes before the guesses below: a build that prints a bell is still a
	// build that is running.
	if t.phase == phaseCommand {
		if t.state != Working {
			t.since = time.Now()
		}
		t.state = Working
		t.scheduleLocked()
		return
	}
	if t.phase == phaseFinished || t.phase == phasePrompt {
		// The shell has the terminal back. A command that ended badly is the one
		// state worth keeping: it stays until the user looks or types again.
		if t.phase == phaseFinished && t.hasExit && t.exit != 0 {
			t.state = Error
			return
		}
		if t.state != Idle {
			t.since = time.Now()
		}
		t.state = Idle
		return
	}
	if spinnerTitle(t.title) {
		t.state = Working
		t.scheduleLocked()
		return
	}
	if time.Since(t.lastOut) < WorkingWindow {
		if t.state != Working {
			t.since = time.Now()
		}
		t.state = Working
		t.scheduleLocked()
		return
	}
	if t.state != Idle {
		t.since = time.Now()
	}
	t.state = Idle
}

// scheduleLocked wakes the tracker when the working window runs out, so a quiet
// session returns to idle without another byte.
func (t *Tracker) scheduleLocked() {
	if t.timer != nil {
		return
	}
	t.timer = time.AfterFunc(WorkingWindow+120*time.Millisecond, func() {
		t.mu.Lock()
		t.timer = nil
		t.recomputeLocked()
		t.mu.Unlock()
		t.emit()
	})
}

// emit calls onChange when the snapshot differs from the last one handed out.
func (t *Tracker) emit() {
	t.mu.Lock()
	s := t.snapshotLocked()
	changed := s.State != t.seen.State || s.Unread != t.seen.Unread || s.Message != t.seen.Message ||
		s.Kind != t.seen.Kind || s.App != t.seen.App || s.Progress != t.seen.Progress || s.Process != t.seen.Process ||
		s.Title != t.seen.Title || s.Cwd != t.seen.Cwd ||
		s.ExitCode != t.seen.ExitCode || s.HasExit != t.seen.HasExit
	if changed {
		t.seen = s
	}
	fn := t.onChange
	t.mu.Unlock()
	if changed && fn != nil {
		fn()
	}
}

// spinnerTitle reports whether a terminal title starts with a spinner, which is
// how a program that does not use OSC 7501 still says it is busy: a braille
// cell, or one of the quarter circles.
func spinnerTitle(title string) bool {
	for _, r := range strings.TrimSpace(title) {
		return spinnerRune(r)
	}
	return false
}

// spinnerRune is the glyph a busy program puts in front of its title. It is
// also what displayTitle takes off, so that a name that only spins in front of
// a sentence does not make the row's name change with every frame.
func spinnerRune(r rune) bool {
	switch {
	case r >= 0x2800 && r <= 0x28FF: // braille
		return true
	case r >= '◐' && r <= '◒': // ◐ ◑ ◒
		return true
	case r == '◓':
		return true
	}
	return false
}

// displayTitle is the terminal title as a row can wear it: one line, no
// control characters, and without the leading spinner a busy program animates.
// A title that was only a spinner becomes empty, which is the program saying
// nothing rather than the shell being called "⠋".
func displayTitle(title string) string {
	title = sanitize(title)
	title = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, title)
	title = strings.TrimSpace(title)
	for title != "" {
		r, size := utf8.DecodeRuneInString(title)
		if !spinnerRune(r) {
			break
		}
		title = strings.TrimSpace(title[size:])
	}
	// Names are drawn in a row with a width to keep, and a program can write a
	// title longer than any row: keep a title's sense without carrying a whole
	// paragraph through every session list.
	const maxTitle = 120
	if utf8.RuneCountInString(title) > maxTitle {
		runes := []rune(title)
		title = strings.TrimSpace(string(runes[:maxTitle])) + "…"
	}
	return title
}

// --- the scanner ---

type eventKind int

const (
	evReport eventKind = iota
	evBell
	evTitle
	evPrompt
	evCommand
	evFinished
	evCwd
	evProgress
	evQuery
)

type event struct {
	kind   eventKind
	report report
	// id and clear are the record a 7501 report addressed and whether it
	// removed it.
	id    string
	clear bool
	text  string
	phase phase
	// code is the exit code an evFinished carries, and hasCode says whether the
	// shell reported one: "133;D" without a code is a finish, not a zero.
	code    int
	hasCode bool
	// progress is an evProgress's number, -1 when the bar is gone.
	progress int
}

// scanner finds the OSC sequences and bells in a program's output, following
// them across reads.
//
// It is byte-oriented, and the seam is UTF-8: the C1 controls 0x9D (OSC) and
// 0x9C (ST) are also ordinary continuation bytes of a three-byte character, so
// a prompt drawn with "❯" (E2 9D AF) used to open an OSC that swallowed every
// report and title after it. The sequences that matter — ESC ] and ESC \ — are
// ASCII, so this scanner reads only those and treats bytes with the high bit
// set as text, which is what a terminal that prints UTF-8 meant them as.
type scanner struct {
	state int // one of the states below, on how far into a sequence it is
	buf   []byte
}

// The scanner's states. They are named because the text state is the one the
// fast path tests for, and a bare 0 there would be a riddle.
const (
	text        = 0 // ordinary output
	afterEsc    = 1 // ESC seen, waiting for the byte that says what it is
	inOSC       = 2 // inside an OSC, collecting its body
	skippingOSC = 3 // inside an OSC too long to keep
	escInOSC    = 4 // ESC inside an OSC, waiting to see whether it is ST
)

const maxOSC = 4096

func (s *scanner) scan(p []byte, fn func(event)) {
	for len(p) > 0 {
		if s.state == text {
			// Ordinary output is the common case by a wide margin, and nothing
			// in it can matter until a byte that can start something arrives.
			// Skipping to it with memchr rather than switching on every byte
			// makes a build log's flood of text eleven times cheaper to follow:
			// 1.5 GB/s became 17.6 GB/s in the benchmark beside this file.
			i := nextControl(p)
			if i < 0 {
				return
			}
			p = p[i:]
		}
		b := p[0]
		p = p[1:]
		switch s.state {
		case text:
			switch b {
			case 0x1b:
				s.state = afterEsc
			case 0x07:
				fn(event{kind: evBell})
			}
		case afterEsc:
			if b == ']' {
				s.begin()
			} else if b != 0x1b {
				s.state = text
			}
		case inOSC, skippingOSC:
			switch b {
			case 0x07:
				s.end(fn)
			case 0x1b:
				s.state = escInOSC
			default:
				if s.state == inOSC {
					s.buf = append(s.buf, b)
					if len(s.buf) > maxOSC {
						s.state, s.buf = skippingOSC, s.buf[:0]
					}
				}
			}
		case escInOSC:
			// ESC inside an OSC: "\" ends it, anything else is the next byte's
			// business.
			if b == '\\' {
				s.end(fn)
			} else {
				s.state = inOSC
			}
		}
	}
}

// nextControl is the first byte that can start something the scanner cares
// about — ESC or BEL — or -1 when the run of text holds neither. Two memchr
// passes beat one loop of switches on everything that reads like a terminal.
func nextControl(p []byte) int {
	esc := bytes.IndexByte(p, 0x1b)
	bell := bytes.IndexByte(p, 0x07)
	switch {
	case esc < 0:
		return bell
	case bell < 0 || esc < bell:
		return esc
	default:
		return bell
	}
}

func (s *scanner) begin() { s.state, s.buf = 2, s.buf[:0] }

func (s *scanner) end(fn func(event)) {
	body := string(s.buf)
	s.state, s.buf = 0, s.buf[:0]
	switch {
	case strings.HasPrefix(body, "7501;"):
		if p, ok := parseReport(body[len("7501;"):]); ok {
			if p.query {
				fn(event{kind: evQuery})
				return
			}
			fn(event{kind: evReport, report: p.rep, id: p.id, clear: p.clear})
		}
	case strings.HasPrefix(body, "133;"):
		if ev, ok := parseShellIntegration(body[len("133;"):]); ok {
			fn(ev)
		}
	case strings.HasPrefix(body, "9;4;"):
		// OSC 9;4 is a progress bar, not a notification, and it shares the 9
		// that ConEmu used for messages: it has to be read before the
		// notification case below, or every bar would arrive as "waiting".
		if ev, ok := parseProgress(body[len("9;4;"):]); ok {
			fn(ev)
		}
	case strings.HasPrefix(body, "7;"):
		if ev, ok := parseCwd(body[len("7;"):]); ok {
			fn(ev)
		}
	case strings.HasPrefix(body, "0;"), strings.HasPrefix(body, "2;"):
		fn(event{kind: evTitle, text: body[2:]})
	case strings.HasPrefix(body, "9;"):
		// ConEmu's notification: shown as a message, not as a state.
		fn(event{kind: evReport, report: report{state: Waiting, message: sanitize(body[2:]), at: time.Now()}})
	}
}

// parseShellIntegration reads an OSC 133 body: the letter that names the point
// in a command's life, then whatever the shell adds after it.
//
//	A  B  the prompt is being drawn: a shell is waiting for a command
//	C     the command has the terminal: a program is running
//	D     the command ended, optionally as "D;<exit code>"
//
// Everything else is passed over, not guessed at: kitty, iTerm2 and VS Code
// hang their own properties off the same sequence ("P", "A;..."), and a parser
// that read those as a state would flip a row on a font setting.
func parseShellIntegration(body string) (event, bool) {
	kind, rest, _ := strings.Cut(body, ";")
	switch kind {
	case "A", "B":
		return event{kind: evPrompt, phase: phasePrompt}, true
	case "C":
		return event{kind: evCommand, phase: phaseCommand}, true
	case "D":
		ev := event{kind: evFinished, phase: phaseFinished}
		code, _, _ := strings.Cut(rest, ";")
		if n, err := strconv.Atoi(strings.TrimSpace(code)); err == nil && n >= 0 && n <= 255 {
			ev.code, ev.hasCode = n, true
		}
		return ev, true
	}
	return event{}, false
}

// parseProgress reads the body of an OSC 9;4 — the bar Windows Terminal,
// ConEmu, WezTerm and kitty draw in the frame or the taskbar: "<state>;<value>".
// State 0 removes the bar, 1 sets it and 2 marks it failed. States 3 and 4 are
// indeterminate and paused, which carry no percentage: the bar is cleared
// rather than drawn at a number the program never gave.
func parseProgress(body string) (event, bool) {
	stateText, rest, _ := strings.Cut(body, ";")
	valueText, _, _ := strings.Cut(rest, ";")
	state, err := strconv.Atoi(strings.TrimSpace(stateText))
	if err != nil {
		return event{}, false
	}
	value := -1
	if n, err := strconv.Atoi(strings.TrimSpace(valueText)); err == nil && n >= 0 && n <= 100 {
		value = n
	}
	switch state {
	case 1, 2:
		if value < 0 {
			return event{}, false
		}
		return event{kind: evProgress, progress: value}, true
	case 0, 3, 4:
		return event{kind: evProgress, progress: -1}, true
	}
	return event{}, false
}

// parseCwd reads the body of an OSC 7: "file://host/path", the directory the
// shell stands in. The path is percent-decoded, because a directory called
// "a b" arrives as "/tmp/a%20b", and a Windows drive keeps its letter —
// file:///C:/dev is C:/dev, not /C:/dev, which is not a path any Windows shell
// can open.
func parseCwd(body string) (event, bool) {
	path := body
	if rest, ok := strings.CutPrefix(path, "file://"); ok {
		// The host stands between the scheme and the next slash; the form
		// file:///tmp has an empty one, and the slash is still the first byte.
		i := strings.IndexByte(rest, '/')
		if i < 0 {
			return event{}, false
		}
		path = rest[i:]
	}
	if unescaped, err := url.PathUnescape(path); err == nil {
		path = unescaped
	}
	path = sanitizePath(path)
	// A trailing separator is not part of the directory's name, but a root is
	// all separator: "/" and "C:/" have to survive being tidied.
	for len(path) > 1 && (path[len(path)-1] == '/' || path[len(path)-1] == '\\') {
		trimmed := path[:len(path)-1]
		if len(trimmed) == 2 && trimmed[1] == ':' {
			break
		}
		path = trimmed
	}
	if len(path) > 2 && path[0] == '/' && path[2] == ':' && isDriveLetter(path[1]) {
		path = path[1:]
	}
	if path == "" {
		return event{}, false
	}
	return event{kind: evCwd, text: path}, true
}

func isDriveLetter(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// sanitizePath keeps a reported directory from carrying control characters
// into the window's chrome, and bounds its length: a row shows a path, not a
// paragraph.
func sanitizePath(s string) string {
	if len(s) > 1024 {
		s = s[:1024]
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// The limits from the 7501 specification. A report that breaks one is
// discarded whole, so a hostile or buggy program cannot grow memory or make
// the terminal do unbounded work.
const (
	maxRecordKey  = 16
	maxMsgEncoded = 2732
	maxMsgDecoded = 2048
	maxTitleEnc   = 256
	maxTitleDec   = 192
	maxAppLen     = 32
	maxIDLen      = 128
	maxIDSegment  = 32
	maxIDDepth    = 8
	// maxRecords bounds the records one terminal keeps. Past it, the record
	// updated least recently makes room.
	maxRecords = 256
)

// parsedReport is one 7501 sequence after parsing: a record to write, a record
// to clear, or a feature-detection query.
type parsedReport struct {
	id    string
	rep   report
	clear bool
	query bool
}

// parseReport reads a 7501 body: "state=blocked:kind=permission:progress=40:
// msg=<base64>:title=<base64>:id=<path>:app=<name>". The syntax and every
// limit are the specification's; a malformed pair is skipped and the rest is
// processed, but a limit violation, a bad state, an invalid id or free text
// that does not decode cleanly discards the whole report.
func parseReport(body string) (parsedReport, bool) {
	if strings.TrimSpace(body) == "?" {
		return parsedReport{query: true}, true
	}
	out := parsedReport{rep: report{progress: -1}}
	hasState := false
	for _, f := range strings.Split(body, ":") {
		k, v, ok := strings.Cut(f, "=")
		if !ok {
			// A malformed pair is skipped; the rest of the report is still
			// processed.
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" || !validKey(k) || !validValue(v) {
			continue
		}
		if len(k) > maxRecordKey {
			return parsedReport{}, false
		}
		switch k {
		case "state":
			hasState = true
			switch v {
			case "idle":
				out.rep.state = Idle
			case "working":
				out.rep.state = Working
			case "done":
				out.rep.state = Idle
				out.rep.done = true
			case "blocked", "waiting":
				// blocked is the specification's word; waiting is what Beacon
				// reported before it read the specification, and both are the
				// same state.
				out.rep.state = Waiting
			case "error":
				out.rep.state = Error
			case "clear":
				out.clear = true
			default:
				// An unrecognized state is not idle: a state added later must
				// not turn into the wrong one on an older terminal.
				return parsedReport{}, false
			}
		case "id":
			if !validID(v) {
				return parsedReport{}, false
			}
			out.id = v
		case "kind":
			if v == "permission" || v == "question" || v == "auth" {
				out.rep.kind = v
			}
		case "progress":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 100 {
				out.rep.progress = n
			}
		case "msg":
			if len(v) > maxMsgEncoded {
				return parsedReport{}, false
			}
			text, ok := decodeText(v)
			if !ok || len(text) > maxMsgDecoded {
				return parsedReport{}, false
			}
			out.rep.message = text
		case "title":
			if len(v) > maxTitleEnc {
				return parsedReport{}, false
			}
			text, ok := decodeText(v)
			if !ok || len(text) > maxTitleDec {
				return parsedReport{}, false
			}
			out.rep.title = text
		case "app":
			if validApp(v) {
				out.rep.app = v
			}
		}
	}
	if out.clear {
		return out, true
	}
	if !hasState {
		// state is required; a report without one is ignored.
		return parsedReport{}, false
	}
	// kind and progress are only meaningful on the states that can carry them.
	if out.rep.state != Waiting {
		out.rep.kind = ""
	}
	if out.rep.state != Working && out.rep.state != Waiting {
		out.rep.progress = -1
	}
	return out, true
}

// validKey is the specification's key grammar: lowercase letters, at most 16.
func validKey(k string) bool {
	for i := 0; i < len(k); i++ {
		if k[i] < 'a' || k[i] > 'z' {
			return false
		}
	}
	return true
}

// validValue is the specification's value set. It excludes ':' and ';' so a
// report needs no escaping, and includes '=' so base64 padding is legal.
func validValue(v string) bool {
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '_' || c == '.' || c == ',' || c == '+' || c == '/' || c == '=' || c == '-':
		default:
			return false
		}
	}
	return true
}

// validID is the record path: slash-separated segments of 1-32 characters,
// eight levels deep and 128 bytes in total. An invalid id discards the report
// rather than falling back to the root, which a malformed id could overwrite.
func validID(id string) bool {
	if id == "" {
		return true
	}
	if len(id) > maxIDLen {
		return false
	}
	segments := strings.Split(id, "/")
	if len(segments) > maxIDDepth {
		return false
	}
	for _, seg := range segments {
		if len(seg) == 0 || len(seg) > maxIDSegment || !validName(seg) {
			return false
		}
	}
	return true
}

// validApp is the app grammar: the same characters as an id segment, at most
// 32. An invalid app is treated as absent, not as a reason to drop the report.
func validApp(app string) bool {
	return len(app) > 0 && len(app) <= maxAppLen && validName(app)
}

// validName is the character set ids and apps share.
func validName(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '_' || c == '.' || c == '+' || c == '-':
		default:
			return false
		}
	}
	return true
}

// decodeText decodes a free-text value: standard base64 with optional padding,
// valid UTF-8, and no control characters. A value that fails any of these
// discards the whole report: a message is drawn in the window's chrome, and a
// program must not be able to smuggle a newline or a terminal control into it.
func decodeText(v string) (string, bool) {
	b, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		b, err = base64.RawStdEncoding.DecodeString(v)
	}
	if err != nil || !utf8.Valid(b) {
		return "", false
	}
	for _, r := range string(b) {
		if r <= 0x1f || r == 0x7f || r >= 0x80 && r <= 0x9f {
			return "", false
		}
	}
	return string(b), true
}

// sanitize drops bidi and invisible formatting characters: a message is drawn in
// the window's chrome, and a program must not be able to reorder it.
func sanitize(s string) string {
	if len(s) > 2048 {
		s = s[:2048]
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200E, r == 0x200F, r == 0x061C:
			return -1
		}
		return r
	}, s)
}
