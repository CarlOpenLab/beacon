package session

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/CarlOpenLab/beacon/internal/protocol"
)

func manifestAt(t *testing.T, dir string) *Manifest {
	t.Helper()
	mf, err := OpenManifest(filepath.Join(dir, "sessions.json"))
	if err != nil {
		t.Fatalf("OpenManifest: %v", err)
	}
	return mf
}

func rec(id, cwd string, at time.Time) Record {
	return Record{ID: id, Cwd: cwd, Shell: "zsh", Cols: 80, Rows: 24,
		CreatedAt: at, SeenAt: at}
}

// What the file is for: the shells are still there in the shape they had, so a
// client that reconnects after a restart is shown the rows it left behind.
func TestAManifestSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	base := time.Now()

	first := manifestAt(t, dir)
	first.Record(rec("b", "/home/carl/dev", base.Add(2*time.Minute)))
	first.Record(rec("a", "/home/carl", base))
	if err := first.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// A restart is a new process reading the same file.
	second := manifestAt(t, dir)
	got := second.List()
	if len(got) != 2 {
		t.Fatalf("records = %d, want 2", len(got))
	}
	// Oldest first, the same order the live list uses.
	if got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("order = %q, %q; want a then b", got[0].ID, got[1].ID)
	}
	if got[1].Cwd != "/home/carl/dev" || got[1].Shell != "zsh" || got[1].Cols != 80 {
		t.Fatalf("the shape was not kept: %+v", got[1])
	}
}

// A shell reopened under the id it had keeps one record, not two: the id is what
// a tab and a saved layout name.
func TestAReopenedShellKeepsOneRecord(t *testing.T) {
	dir := t.TempDir()
	base := time.Now()
	mf := manifestAt(t, dir)
	mf.Record(rec("a", "/home/carl", base))
	mf.Record(rec("a", "/home/carl/dev/beacon", base))
	got := mf.List()
	if len(got) != 1 {
		t.Fatalf("records = %d, want 1", len(got))
	}
	if got[0].Cwd != "/home/carl/dev/beacon" {
		t.Fatalf("cwd = %q, want the newer directory", got[0].Cwd)
	}
}

func TestForgettingAShellDropsItsRecord(t *testing.T) {
	dir := t.TempDir()
	base := time.Now()
	mf := manifestAt(t, dir)
	mf.Record(rec("a", "/home/carl", base))
	mf.Record(rec("b", "/tmp", base.Add(time.Minute)))
	mf.Forget("a")
	if err := mf.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got := manifestAt(t, dir).List()
	if len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("records after forgetting a = %+v, want only b", got)
	}
}

// The list is a memory of what was running, not an archive: a record nobody has
// seen for a week ages out, and the oldest go first past the cap.
func TestRecordsAgeOutAndTheOldestGoPastTheCap(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()

	mf := manifestAt(t, dir)
	mf.Record(rec("stale", "/tmp", now.Add(-recordKeep-time.Hour)))
	if got := mf.List(); len(got) != 0 {
		t.Fatalf("a record past its keep survived: %+v", got)
	}

	cap := manifestAt(t, dir)
	for i := 0; i < maxRecords+5; i++ {
		cap.Record(rec(string(rune('a'+i%26))+string(rune('a'+i/26)), "/tmp", now.Add(time.Duration(i)*time.Second)))
	}
	got := cap.List()
	if len(got) != maxRecords {
		t.Fatalf("records = %d, want the cap of %d", len(got), maxRecords)
	}
}

// A manifest written by anything but this package is reported and left alone:
// the daemon starts with no memory rather than refusing to run, and the caller
// decides not to overwrite what it could not read.
func TestAnUnreadableManifestIsReportedAndLeftEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sessions.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	mf, err := OpenManifest(path)
	if err == nil {
		t.Fatal("an unreadable manifest was accepted")
	}
	if mf == nil || len(mf.List()) != 0 {
		t.Fatalf("manifest after a failed read = %+v, want an empty one", mf)
	}
}

// A restart in the middle of a write must not lose the previous manifest, and
// the file must not be readable by anyone else.
func TestTheManifestIsReplacedWholeAndPrivately(t *testing.T) {
	dir := t.TempDir()
	mf := manifestAt(t, dir)
	mf.Record(rec("a", "/home/carl", time.Now()))
	if err := mf.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "sessions.json" {
			t.Fatalf("a temporary file was left behind: %q", e.Name())
		}
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(filepath.Join(dir, "sessions.json"))
		if err != nil {
			t.Fatal(err)
		}
		if perm := st.Mode().Perm(); perm != 0o600 {
			t.Fatalf("manifest permissions = %v, want 0600", perm)
		}
	}
}

// Lists are built several times a second on a busy machine, so a flush right
// after a write is skipped; Save is the door that writes anyway, which is what a
// daemon that is stopping uses.
func TestAFlushIsQuietAndSaveIsNot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sessions.json")
	mf := manifestAt(t, dir)
	mf.Record(rec("a", "/home/carl", time.Now()))
	if err := mf.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	mf.Record(rec("a", "/home/carl/dev", time.Now()))
	if err := mf.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	quiet, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(quiet) != string(before) {
		t.Fatal("a flush inside the quiet period rewrote the file")
	}

	if err := mf.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(saved) == string(before) {
		t.Fatalf("Save did not write the newer directory:\n%s", saved)
	}
}

// --- what the manager does with the manifest ---

// A shell a live session has taken back is not offered back a second time: the
// row would name an id that two things claim.
func TestLiveSessionsAreNotOfferedBack(t *testing.T) {
	dir := t.TempDir()
	mf := manifestAt(t, dir)
	mf.Record(rec("a", "/home/carl", time.Now()))
	mf.Record(rec("b", "/tmp", time.Now().Add(time.Minute)))

	m := NewManager()
	m.Persist(mf)
	m.sessions["a"] = &Session{ID: "a"}

	got := m.Restored()
	if len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("restored = %+v, want only b", got)
	}
}

// The one decision that makes a restart possible: when the daemon is stopping,
// a shell that ends is ending because the daemon is ending, so its record is
// what the next start reads — not something to forget.
func TestARecordOutlivesAShellOnlyWhenTheDaemonIsStopping(t *testing.T) {
	dir := t.TempDir()
	mf := manifestAt(t, dir)
	mf.Record(rec("a", "/home/carl", time.Now()))
	mf.Record(rec("b", "/tmp", time.Now()))

	m := NewManager()
	m.Persist(mf)

	// A shell the user ended is forgotten: they watched it exit.
	m.Forget("a")
	if got := mf.List(); len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("records after a shell exited = %+v, want only b", got)
	}

	// A shell the daemon took with it is exactly what the manifest is for.
	m.stopping = true
	m.Forget("b")
	if got := mf.List(); len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("records after the daemon stopped = %+v, want b kept", got)
	}
}

// Touch writes down live shells and only live ones: refreshing a recoverable row
// on every list would keep a shell nobody has opened alive forever.
func TestTouchRecordsLiveShellsOnly(t *testing.T) {
	dir := t.TempDir()
	mf := manifestAt(t, dir)
	m := NewManager()
	m.Persist(mf)

	created := time.Now().UTC().Format(time.RFC3339Nano)
	m.Touch([]protocol.Summary{
		{SessionID: "live", Cwd: "/home/carl/dev", Shell: "zsh", Cols: 100, Rows: 30, Alive: true, CreatedAt: created},
		{SessionID: "gone", Cwd: "/tmp", Alive: false, Recoverable: true, CreatedAt: created},
	})
	got := mf.List()
	if len(got) != 1 || got[0].ID != "live" {
		t.Fatalf("records = %+v, want only the live shell", got)
	}
	if got[0].Cwd != "/home/carl/dev" || got[0].Cols != 100 || got[0].Rows != 30 {
		t.Fatalf("the live shape was not recorded: %+v", got[0])
	}
}
