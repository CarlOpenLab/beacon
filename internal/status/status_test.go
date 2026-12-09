package status

import (
	"encoding/base64"
	"testing"
	"time"
)

// oscReport builds an OSC 7501 sequence, the way a program writes one.
func oscReport(state string, fields ...string) []byte {
	body := "7501;state=" + state
	for _, f := range fields {
		body += ":" + f
	}
	return []byte("\x1b]" + body + "\x1b\\")
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func newTracker() (*Tracker, *int) {
	changes := 0
	tr := New(func() { changes++ })
	return tr, &changes
}

func TestAProgramStateIsBelieved(t *testing.T) {
	tr, changes := newTracker()
	tr.Observe(oscReport("working", "progress=40", "msg="+b64("Migrating the database")))
	got := tr.Snapshot()
	if got.State != Working || got.Progress != 40 || got.Message != "Migrating the database" {
		t.Fatalf("working report: %+v", got)
	}
	if *changes == 0 {
		t.Fatal("a state change did not tell anyone")
	}

	tr.Observe(oscReport("blocked", "kind=permission", "msg="+b64("Approve the deploy?")))
	got = tr.Snapshot()
	if got.State != Waiting || got.Kind != "permission" || !got.Unread {
		t.Fatalf("blocked report: %+v", got)
	}

	tr.Observe(oscReport("error", "msg="+b64("build failed")))
	got = tr.Snapshot()
	if got.State != Error || !got.Unread || got.Message != "build failed" {
		t.Fatalf("error report: %+v", got)
	}

	// Typing answers whatever was waiting: the state goes back to working, and
	// the message that was waiting for an answer goes with the answer.
	tr.Typed()
	got = tr.Snapshot()
	if got.State != Working || got.Unread || got.Message != "" {
		t.Fatalf("after typing: %+v", got)
	}
}

func TestADoneReportIsUnreadUntilSeen(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("done", "msg="+b64("Deployed to staging")))
	got := tr.Snapshot()
	if got.State != Idle || !got.Unread || got.Message != "Deployed to staging" {
		t.Fatalf("done report: %+v", got)
	}
	tr.Viewed()
	if got = tr.Snapshot(); got.Unread {
		t.Fatal("looking at the session did not mark it read")
	}
}

func TestAnUnknownReportIsDiscardedWhole(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("working", "progress=10"))
	tr.Observe(oscReport("dancing", "progress=90", "msg="+b64("nonsense")))
	got := tr.Snapshot()
	if got.State != Working || got.Progress != 10 || got.Message != "" {
		t.Fatalf("a report with a bad state changed the tracker: %+v", got)
	}
	// A sequence with no state is nothing at all.
	tr.Observe([]byte("\x1b]7501;progress=70\x1b\\"))
	if got := tr.Snapshot(); got.Progress != 10 {
		t.Fatalf("a stateless report changed the progress: %+v", got)
	}
}

func TestAReportSplitAcrossReadsIsStillOneReport(t *testing.T) {
	tr, _ := newTracker()
	full := oscReport("waiting", "kind=question", "msg="+b64("Which database?"))
	for _, b := range full {
		tr.Observe([]byte{b})
	}
	got := tr.Snapshot()
	if got.State != Waiting || got.Kind != "question" || got.Message != "Which database?" {
		t.Fatalf("split report: %+v", got)
	}
}

func TestABellWaitsForTheUser(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe([]byte("some output\x07"))
	if got := tr.Snapshot(); got.State != Waiting {
		t.Fatalf("a bell did not wait: %+v", got)
	}
	tr.Typed()
	if got := tr.Snapshot(); got.State == Waiting {
		t.Fatalf("typing did not answer the bell: %+v", got)
	}
}

func TestASpinnerTitleMeansWorking(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe([]byte("\x1b]0;⠋ running tests\x07"))
	if got := tr.Snapshot(); got.State != Working {
		t.Fatalf("a spinner title did not mean working: %+v", got)
	}
	for _, title := range []string{"◐ building", "◓ zsh", "⠙ npm"} {
		if !spinnerTitle(title) {
			t.Errorf("%q is not read as a spinner", title)
		}
	}
	for _, title := range []string{"zsh", "~/dev", "", "· done"} {
		if spinnerTitle(title) {
			t.Errorf("%q is read as a spinner", title)
		}
	}
}

func TestTheTerminalTitleNamesTheSession(t *testing.T) {
	tr, changes := newTracker()
	tr.Observe([]byte("\x1b]2;⠋ build the parser\x1b\\"))
	got := tr.Snapshot()
	if got.Title != "build the parser" {
		t.Fatalf("title = %q, want the title without its spinner", got.Title)
	}
	if *changes == 0 {
		t.Fatal("a title did not tell anyone")
	}

	// The spinner is the program's clock, not its name: another frame of it is
	// not a change a client needs to hear about.
	before := *changes
	tr.Observe([]byte("\x1b]2;⠙ build the parser\x07"))
	if got := tr.Snapshot().Title; got != "build the parser" {
		t.Fatalf("title = %q after another spinner frame", got)
	}
	if *changes != before {
		t.Fatalf("a spinner frame was reported as a name change (%d -> %d)", before, *changes)
	}

	// An agent renames its terminal as it moves on, and the row follows.
	tr.Observe([]byte("\x1b]0;reviewing the patch\x07"))
	if got := tr.Snapshot().Title; got != "reviewing the patch" {
		t.Fatalf("title = %q after a rename", got)
	}

	// An empty title is a program clearing its name.
	tr.Observe([]byte("\x1b]0;\x07"))
	if got := tr.Snapshot().Title; got != "" {
		t.Fatalf("title = %q after it was cleared, want empty", got)
	}
}

// A prompt drawn in UTF-8 must not be read as a control sequence: the byte
// 0x9D is both the C1 OSC and the middle of "❯", and a scanner that took it for
// the control swallowed the title the prompt was followed by.
func TestAUTF8PromptIsNotAnOSC(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe([]byte("\x1b[1;32m\xe2\x9d\xaf\x1b[0m \x1b]0;Alpha task\x07"))
	if got := tr.Snapshot().Title; got != "Alpha task" {
		t.Fatalf("title = %q, want the title after a UTF-8 prompt", got)
	}
	tr.Observe([]byte("\xe2\x9d\xaf \x1b]7501;state=working\x1b\\"))
	if got := tr.Snapshot().State; got != Working {
		t.Fatalf("state = %q, want the report after a UTF-8 prompt", got)
	}
}

func TestOutputWorksAndThenGoesQuiet(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe([]byte("compiling…"))
	if got := tr.Snapshot(); got.State != Working {
		t.Fatalf("output did not count as working: %+v", got)
	}
	// The wakeup the tracker scheduled turns it back to idle without another
	// byte, which is what a finished command looks like from a byte pipe.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if tr.Snapshot().State == Idle {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("output stayed working: %+v", tr.Snapshot())
}

func TestAnExitEndsTheSession(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("working"))
	tr.Exited()
	if got := tr.Snapshot(); got.State != Exited {
		t.Fatalf("exit: %+v", got)
	}
	// A state a program reported does not outlive the shell it was reported in.
	if got := tr.Snapshot(); got.Message != "" {
		t.Fatalf("a dead shell still carries a message: %+v", got)
	}
}

func TestAMessageCannotReorderTheChrome(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("waiting", "msg="+b64("ok\u202egnp.exe")))
	if got := tr.Snapshot(); got.Message != "okgnp.exe" {
		t.Fatalf("bidi characters were kept: %q", got.Message)
	}
}

// The foreground program is part of the snapshot, and a change of program is a
// change worth a frame: it is the chip a card's header reads.
func TestTheForegroundProgramJoinsTheSnapshot(t *testing.T) {
	tr := New(nil)
	changes := 0
	tr.onChange = func() { changes++ }
	tr.SetProcess("claude")
	if got := tr.Snapshot().Process; got != "claude" {
		t.Fatalf("process = %q", got)
	}
	if changes != 1 {
		t.Fatalf("the first program was not reported: %d changes", changes)
	}
	tr.SetProcess("claude")
	if changes != 1 {
		t.Fatalf("the same program was reported again: %d changes", changes)
	}
	tr.SetProcess("zsh")
	if changes != 2 {
		t.Fatalf("the new program was not reported: %d changes", changes)
	}
}

// --- shell integration (OSC 133, OSC 7, OSC 9;4) ---

// osc133 builds a shell integration sequence the way a shell's prompt hook
// writes one: the letter, then whatever that shell adds after it.
func osc133(body string) []byte { return []byte("\x1b]133;" + body + "\x1b\\") }

// osc7 builds the directory report a shell writes on every prompt.
func osc7(url string) []byte { return []byte("\x1b]7;" + url + "\x1b\\") }

// osc94 builds the progress bar a program draws with the 9;4 that ConEmu and
// Windows Terminal use.
func osc94(body string) []byte { return []byte("\x1b]9;4;" + body + "\x1b\\") }

func TestShellIntegrationSaysWhatTheCommandIsDoing(t *testing.T) {
	tr, changes := newTracker()
	// A prompt means the shell is waiting for a command, which is idle here.
	tr.Observe(osc133("A"))
	if got := tr.Snapshot(); got.State != Idle || got.Unread {
		t.Fatalf("at a prompt: %+v", got)
	}
	// C is the point where the shell hands the terminal to the program: from
	// here the row is working even though nothing has printed yet.
	tr.Observe(osc133("C"))
	if got := tr.Snapshot(); got.State != Working {
		t.Fatalf("a running command: %+v", got)
	}
	before := *changes
	tr.Observe(osc133("D;0"))
	got := tr.Snapshot()
	if got.State != Idle {
		t.Fatalf("a command that succeeded: %+v", got)
	}
	if !got.HasExit || got.ExitCode != 0 {
		t.Fatalf("exit code = %d (has = %v), want a reported zero", got.ExitCode, got.HasExit)
	}
	if got.Unread {
		t.Fatal("a command that succeeded asked to be looked at")
	}
	if *changes == before {
		t.Fatal("the end of a command did not tell anyone")
	}
}

func TestAFailingCommandStaysRedUntilItIsAnswered(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(osc133("C"))
	tr.Observe(osc133("D;1"))
	got := tr.Snapshot()
	if got.State != Error || !got.Unread || !got.HasExit || got.ExitCode != 1 {
		t.Fatalf("a failing command: %+v", got)
	}
	// Typing is the answer: the row goes back to a prompt, and the code of the
	// command that failed is still there to read.
	tr.Typed()
	got = tr.Snapshot()
	if got.State != Idle || got.Unread {
		t.Fatalf("after typing: %+v", got)
	}
	if !got.HasExit || got.ExitCode != 1 {
		t.Fatalf("the exit code was forgotten: %+v", got)
	}
}

// A shell integration that reports no code is a finish, not a zero: the row
// must not claim a command succeeded because nobody said what it exited with.
func TestAFinishWithNoCodeClaimsNothing(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(osc133("C"))
	tr.Observe(osc133("D"))
	got := tr.Snapshot()
	if got.State != Idle || got.HasExit {
		t.Fatalf("a finish with no code: %+v", got)
	}
}

func TestTheCommandLifecycleArrivesOneByteAtATime(t *testing.T) {
	tr, _ := newTracker()
	for _, b := range osc133("C") {
		tr.Observe([]byte{b})
	}
	if got := tr.Snapshot().State; got != Working {
		t.Fatalf("state = %q after a split C, want working", got)
	}
	for _, b := range osc133("D;42") {
		tr.Observe([]byte{b})
	}
	got := tr.Snapshot()
	if got.State != Error || got.ExitCode != 42 {
		t.Fatalf("split D: %+v", got)
	}
}

// The two reports fight over the same row, and the shell wins the one thing it
// can prove: a command that ended is over, whatever the program inside it was
// saying a moment before.
func TestAFinishedCommandClearsWhatTheProgramClaimed(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("working", "progress=90"))
	tr.Observe(osc133("D;1"))
	got := tr.Snapshot()
	if got.State != Error || got.Progress != -1 {
		t.Fatalf("after the command failed: %+v", got)
	}
	if got.Message != "" {
		t.Fatalf("a dead program's message survived: %q", got.Message)
	}
}

// An error a program reported is the program's own answer, and it stays until
// the user looks, even though the command that carried it has ended.
func TestAProgramsErrorOutlivesItsCommand(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("error", "msg="+b64("build failed")))
	tr.Observe(osc133("D;0"))
	got := tr.Snapshot()
	if got.State != Error || got.Message != "build failed" || !got.Unread {
		t.Fatalf("a reported error: %+v", got)
	}
}

// A prompt is proof that whatever was waiting for the user is gone: a shell
// does not draw one while a program holds the terminal.
func TestAPromptProvesTheWaitingProgramIsGone(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("blocked", "kind=permission", "msg="+b64("Approve?")))
	if got := tr.Snapshot(); got.State != Waiting || got.Kind != "permission" {
		t.Fatalf("blocked: %+v", got)
	}
	tr.Observe(osc133("A"))
	got := tr.Snapshot()
	if got.State != Idle || got.Message != "" || got.Kind != "" {
		t.Fatalf("after the prompt came back: %+v", got)
	}
}

// kitty, iTerm2 and VS Code hang their own properties off 133. A parser that
// read them as a state would flip a row on a prompt-drawing setting.
func TestShellIntegrationPropertiesAreNotStates(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(osc133("C"))
	tr.Observe(osc133("A;aid=17;cl=m"))
	tr.Observe(osc133("P;k=v"))
	if got := tr.Snapshot().State; got != Idle {
		t.Fatalf("state = %q, want the A read and the P passed over", got)
	}
}

func TestTheDirectoryTheShellReports(t *testing.T) {
	tr, changes := newTracker()
	tr.Observe(osc7("file://c9/tmp/a%20b"))
	if got := tr.Snapshot().Cwd; got != "/tmp/a b" {
		t.Fatalf("cwd = %q, want the decoded path", got)
	}
	if *changes == 0 {
		t.Fatal("a reported directory did not tell anyone")
	}
	// A BEL-terminated report is the same report.
	tr.Observe([]byte("\x1b]7;file://host/Users/carl/dev\x07"))
	if got := tr.Snapshot().Cwd; got != "/Users/carl/dev" {
		t.Fatalf("cwd = %q after a BEL", got)
	}
	// The same directory again is not a change a client needs to hear about:
	// a shell writes this on every prompt.
	before := *changes
	tr.Observe(osc7("file://host/Users/carl/dev"))
	if *changes != before {
		t.Fatalf("an unchanged directory was reported again (%d -> %d)", before, *changes)
	}
}

// A Windows drive keeps its letter: file:///C:/dev is C:/dev, not /C:/dev,
// which no Windows shell can open.
func TestAReportedWindowsDirectoryKeepsItsDrive(t *testing.T) {
	for _, url := range []string{"file:///C:/dev/beacon", "file://host/C:/dev/beacon"} {
		tr, _ := newTracker()
		tr.Observe(osc7(url))
		if got := tr.Snapshot().Cwd; got != "C:/dev/beacon" {
			t.Errorf("%s: cwd = %q, want C:/dev/beacon", url, got)
		}
	}
	// Roots survive being tidied.
	tr, _ := newTracker()
	tr.Observe(osc7("file:///"))
	if got := tr.Snapshot().Cwd; got != "/" {
		t.Fatalf("cwd = %q, want the root", got)
	}
}

// The directory is drawn in the window's chrome, so a shell must not be able to
// put control characters in it.
func TestAReportedDirectoryCannotCarryControlCharacters(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(osc7("file://host/tmp/\x1b[31mred\x07"))
	if got := tr.Snapshot().Cwd; got == "/tmp/\x1b[31mred" {
		t.Fatalf("control characters were kept: %q", got)
	}
}

// OSC 9;4 shares the 9 that ConEmu used for messages. Read as a notification it
// would make every progress bar a row that says it is waiting for the user.
func TestAProgressBarIsNotANotification(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(osc94("1;40"))
	got := tr.Snapshot()
	if got.Progress != 40 {
		t.Fatalf("progress = %d, want 40", got.Progress)
	}
	if got.State == Waiting || got.Message != "" {
		t.Fatalf("a progress bar was read as a notification: %+v", got)
	}
	// Removing the bar removes the number; indeterminate and paused carry no
	// number, and a bar drawn at a guess would be a lie.
	for _, body := range []string{"0", "3", "4"} {
		tr.Observe(osc94(body))
		if got := tr.Snapshot().Progress; got != -1 {
			t.Errorf("9;4;%s: progress = %d, want none", body, got)
		}
	}
}

// A program's own report is a better answer than the bar it also draws.
func TestAProgramsOwnProgressWinsOverTheBar(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe(oscReport("working", "progress=70"))
	tr.Observe(osc94("1;10"))
	if got := tr.Snapshot().Progress; got != 70 {
		t.Fatalf("progress = %d, want the report's 70", got)
	}
}

// The ConEmu notification 9 has always carried is still a message.
func TestAPlainNotificationIsStillAMessage(t *testing.T) {
	tr, _ := newTracker()
	tr.Observe([]byte("\x1b]9;Build finished\x07"))
	got := tr.Snapshot()
	if got.State != Waiting || got.Message != "Build finished" {
		t.Fatalf("notification: %+v", got)
	}
}

// BenchmarkOutputScan is why the scanner skips text with memchr instead of
// switching on every byte. Terminal output is overwhelmingly text that changes
// nothing, and a build log must cost almost nothing to follow: 1.5 GB/s became
// 17.6 GB/s when the skip was added.
func BenchmarkOutputScan(b *testing.B) {
	line := []byte("ordinary terminal output, words and numbers 12345\n")
	p := make([]byte, 0, 64<<10)
	for len(p) < 64<<10 {
		p = append(p, line...)
	}
	p = append(p, []byte("\x1b]7501;state=working:progress=40\x1b\\")...)

	tr := New(nil)
	b.SetBytes(int64(len(p)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.Observe(p)
	}
}
