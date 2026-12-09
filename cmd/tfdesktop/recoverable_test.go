package main

// A machine that restarted offers back the shells it took with it. The row is
// an offer, not a shell: it is not alive, it has no tab, and picking it asks
// for a shell under the id the row carried — the same shell continued, not a
// second identity beside it. This drives the whole way: a manifest written
// before the hub starts, the row the window draws from it, the pick, and the
// live shell that comes back under the old id.

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CarlOpenLab/beacon/internal/protocol"
	sessionpkg "github.com/CarlOpenLab/beacon/internal/session"
	"github.com/CarlOpenLab/beacon/locales"
)

// The row is drawn as an offer: the reopen control is there before the pointer
// is, because the row has nothing else it can do.
func TestARecoverableRowDrawsTheReopenControl(t *testing.T) {
	w, _ := newTestShellWindow(t)
	w.live = []protocol.Summary{{
		SessionID: "s9", Title: "the old name", Cwd: "/tmp", Recoverable: true,
	}}
	tt := drawNav(t, w)
	if _, ok := tt.Find(locales.TabReopen()); !ok {
		t.Fatalf("the recoverable row draws no reopen control; labels: %v", tt.Texts())
	}
}

func TestAPickingARecoveredRowOpensTheShellUnderItsOwnID(t *testing.T) {
	dir := t.TempDir()
	const id = "s41"
	now := time.Now().Add(-time.Hour)
	manifest := map[string]any{
		"version": 1,
		"records": []sessionpkg.Record{{
			ID: id, Cwd: dir, Shell: testShell(), Title: "the old name",
			Cols: 80, Rows: 24, CreatedAt: now, SeenAt: now,
		}},
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	path := filepath.Join(dir, "sessions.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	f := newFleetKeepingSessions(ctx, log.New(io.Discard, "", 0), path)
	t.Cleanup(func() {
		f.Hub().Manager().Shutdown()
		f.Close()
	})

	w, _ := newTestShellWindow(t)
	w.fleet = f
	w.local = openLocalLink(f.Hub())
	w.local.onSessions = w.sessionsArrived
	w.local.onGone = w.linkGone

	var row sessionEntry
	drainFor(t, w, func() bool {
		for _, e := range w.sessionEntries() {
			if e.session == id {
				row = e
				return true
			}
		}
		return false
	})
	if !row.recoverable {
		t.Fatalf("the row for %s is not marked recoverable: %+v", id, row)
	}
	if row.alive {
		t.Fatalf("a shell a restart took is claimed to be running: %+v", row)
	}
	if row.end != nil {
		t.Fatal("the row offers to end a process that does not exist")
	}
	if row.label != "the old name" {
		t.Fatalf("the row is named %q, want the name the manifest kept", row.label)
	}

	row.pick()

	// Wait for the whole answer, not the first sign of it: the tab becomes
	// alive when the create is answered, while the machine's own list and the
	// row that reads it catch up a frame later. Asserting between those two is
	// how this test used to fail only when the machine was busy.
	var live []protocol.Summary
	drainFor(t, w, func() bool {
		live = live[:0]
		for _, s := range f.Hub().Sessions() {
			if s.SessionID == id {
				live = append(live, s)
			}
		}
		if len(live) != 1 || !live[0].Alive || live[0].Recoverable || live[0].Title != "the old name" {
			return false
		}
		if liveCount(f) != 1 {
			return false
		}
		rows := 0
		for _, e := range w.sessionEntries() {
			if e.session != id {
				continue
			}
			if e.recoverable {
				return false
			}
			rows++
		}
		return rows == 1
	})
	if len(live) != 1 {
		t.Fatalf("the reopen made %d sessions named %s, want one", len(live), id)
	}
	if !live[0].Alive || live[0].Recoverable {
		t.Fatalf("the reopened session = %+v, want a live shell", live[0])
	}
	if live[0].Title != "the old name" {
		t.Fatalf("the reopened shell is named %q, want the manifest's name", live[0].Title)
	}
	if n := liveCount(f); n != 1 {
		t.Fatalf("the machine runs %d shells after the reopen, want one", n)
	}

	// One shell is one row: the offer must not stand beside the shell it became.
	rows := 0
	for _, e := range w.sessionEntries() {
		if e.session == id {
			rows++
			if e.recoverable {
				t.Fatalf("the row is still an offer after the shell came back: %+v", e)
			}
		}
	}
	if rows != 1 {
		t.Fatalf("the panel lists %d rows for %s, want one", rows, id)
	}
}
