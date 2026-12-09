package hub_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CarlOpenLab/beacon/internal/hub"
	"github.com/CarlOpenLab/beacon/internal/session"
)

// A restart takes the processes and leaves the shape. What a client sees after
// it is the rows it left behind, marked as recoverable — not an empty list that
// makes the person remember what they had open.
func TestShellsAreOfferedBackAfterARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	now := time.Now()
	mf, err := session.OpenManifest(path)
	if err != nil {
		t.Fatalf("OpenManifest: %v", err)
	}
	mf.Record(session.Record{ID: "s1", Cwd: "/home/carl/dev", Shell: "zsh",
		Title: "build the parser", Cols: 120, Rows: 40, CreatedAt: now, SeenAt: now})
	mf.Record(session.Record{ID: "s2", Cwd: "/tmp", Shell: "bash",
		Cols: 80, Rows: 24, CreatedAt: now.Add(time.Second), SeenAt: now})
	if err := mf.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	h := hub.New(hub.Options{SessionsFile: path})
	defer h.Manager().Shutdown()

	rows := h.Sessions()
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want the two shells the machine had", len(rows))
	}
	got := rows[0]
	if !got.Recoverable || got.Alive {
		t.Fatalf("the row is not marked recoverable: %+v", got)
	}
	// The shape is what is on offer: the directory to open in, the name the row
	// had, the rectangle it was drawn in, under the id it had.
	if got.SessionID != "s1" || got.Cwd != "/home/carl/dev" || got.Title != "build the parser" ||
		got.Cols != 120 || got.Rows != 40 || got.Shell != "zsh" {
		t.Fatalf("the saved shape was not offered back: %+v", got)
	}
	// Oldest first, like the live list, so the two orders compose.
	if rows[1].SessionID != "s2" {
		t.Fatalf("order = %q after %q, want s1 then s2", rows[1].SessionID, rows[0].SessionID)
	}
}

// Writing shells down is something a binary asks for. A hub that was not given
// a file offers nothing back, or every test and every embedded hub would inherit
// a machine's history.
func TestAHubWithoutAFileOffersNothingBack(t *testing.T) {
	h := hub.New(hub.Options{})
	defer h.Manager().Shutdown()
	if rows := h.Sessions(); len(rows) != 0 {
		t.Fatalf("rows = %+v, want none", rows)
	}
}

// A manifest that cannot be read is not a reason to refuse to serve shells: the
// machine starts with no memory of the last run, and the file is left as it was
// rather than overwritten with the empty thing this process understood.
func TestAnUnreadableManifestDoesNotStopTheHub(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := hub.New(hub.Options{SessionsFile: path})
	defer h.Manager().Shutdown()

	if rows := h.Sessions(); len(rows) != 0 {
		t.Fatalf("rows = %+v, want none", rows)
	}
	kept, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(kept) != "{not json" {
		t.Fatalf("the unreadable file was overwritten: %q", kept)
	}
}
