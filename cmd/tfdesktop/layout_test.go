package main

// The window's arrangement survives a restart: the strip's order, the tab that
// was on screen, and the split that grouped two of them. The shells themselves
// do not survive, so the split is put back when its panes come back — which is
// the difference between the rows returning and the window returning.

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	sessionpkg "github.com/CarlOpenLab/beacon/internal/session"
	"github.com/CarlOpenLab/beacon/internal/settings"
)

// storeWithLayout is a settings store whose file already holds an arrangement,
// as the previous run left it.
func storeWithLayout(t *testing.T, layout *settings.Layout) (*settings.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st := settings.Load(dir)
	st.Layout = layout
	if err := settings.Save(dir, st); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
	return settings.Open(dir), dir
}

// twoPaneLayout is one split of s1 beside s2, with s2 on screen, as a window
// that had both open would leave it.
func twoPaneLayout() *settings.Layout {
	return &settings.Layout{
		Tabs: []settings.LayoutTab{
			{Session: "s1"},
			{Session: "s2"},
		},
		Active: &settings.LayoutTab{Session: "s2"},
		Trees: []settings.LayoutTree{{
			Split: &settings.LayoutSplit{
				Side: true,
				Pct:  40,
				A:    &settings.LayoutSplit{Session: "s1"},
				B:    &settings.LayoutSplit{Session: "s2"},
			},
			Focus: "s2",
		}},
	}
}

func TestTheLastRunsSplitComesBackOnTheShellsItNames(t *testing.T) {
	f := newTestFleet(t)
	// A shell on Windows holds its working directory, so a temporary one is
	// asked for only where the platform can let it go (see testDir).
	dir := testDir(t)
	for _, id := range []string{"s1", "s2"} {
		if _, err := f.Hub().Create(id, 80, 24, dir, testShell(), ""); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}

	store, settingsDir := storeWithLayout(t, twoPaneLayout())
	w := newWindow(f, store, testShell(), dir)

	drainFor(t, w, func() bool {
		return w.tabOf(machineLocal, "s1") != nil && w.tabOf(machineLocal, "s2") != nil
	})

	if len(w.order) != 2 {
		t.Fatalf("the strip holds %d tabs, want the two the layout names", len(w.order))
	}
	if w.split == nil || w.split.leaf() || !w.split.side {
		t.Fatalf("the split is not the side-by-side one the layout names: %+v", w.split)
	}
	if math.Abs(float64(w.split.pct-40)) > 0.01 {
		t.Fatalf("the divider is at %.1f%%, want the saved 40%%", w.split.pct)
	}
	if w.focus == nil || w.focus.tab == nil || w.focus.tab.id != "s2" {
		t.Fatalf("the focused pane is not the saved one: %+v", w.focus)
	}
	if got := w.activeTab(); got == nil || got.id != "s2" {
		t.Fatalf("the tab on screen = %+v, want the saved s2", got)
	}
	if tb := w.tabs[w.order[0]]; tb == nil || tb.id != "s1" {
		t.Fatalf("the strip starts with %+v, want s1", tb)
	}
	for _, tb := range []*tab{w.tabOf(machineLocal, "s1"), w.tabOf(machineLocal, "s2")} {
		if tb == nil || tb.ws != w.ws {
			t.Fatalf("a pane of the restored split does not belong to the workspace on screen: %+v", tb)
		}
	}

	// And what the window now holds is what the next run will read.
	w.saveLayoutNow()
	got := settings.Load(settingsDir).Layout
	if got == nil || len(got.Tabs) != 2 || got.Tabs[0].Session != "s1" || got.Tabs[1].Session != "s2" {
		t.Fatalf("saved tabs = %+v, want s1 then s2", got)
	}
	if got.Active == nil || got.Active.Session != "s2" {
		t.Fatalf("saved active tab = %+v, want s2", got.Active)
	}
	if len(got.Trees) != 1 || got.Trees[0].Split == nil || !got.Trees[0].Split.Side {
		t.Fatalf("saved trees = %+v, want the one split", got.Trees)
	}
	if got.Trees[0].Split.A == nil || got.Trees[0].Split.A.Session != "s1" ||
		got.Trees[0].Split.B == nil || got.Trees[0].Split.B.Session != "s2" {
		t.Fatalf("saved tree leaves = %+v, want s1 and s2", got.Trees[0].Split)
	}
}

func TestAutoReopenOpensTheSavedShellsUnderTheirIDs(t *testing.T) {
	sessionsDir := t.TempDir()
	now := time.Now().Add(-time.Hour)
	records := []sessionpkg.Record{
		{ID: "s1", Cwd: sessionsDir, Shell: testShell(), Title: "one", Cols: 80, Rows: 24, CreatedAt: now, SeenAt: now},
		{ID: "s2", Cwd: sessionsDir, Shell: testShell(), Title: "two", Cols: 80, Rows: 24, CreatedAt: now.Add(time.Minute), SeenAt: now},
	}
	data, err := json.Marshal(map[string]any{"version": 1, "records": records})
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	sessionsFile := filepath.Join(sessionsDir, "sessions.json")
	if err := os.WriteFile(sessionsFile, data, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	f := newFleetKeepingSessions(ctx, log.New(io.Discard, "", 0), sessionsFile)
	t.Cleanup(func() {
		f.Hub().Manager().Shutdown()
		f.Close()
	})

	store, settingsDir := storeWithLayout(t, twoPaneLayout())
	st := store.Get()
	st.AutoReopen = true
	if err := settings.Save(settingsDir, st); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	w := newWindow(f, settings.Open(settingsDir), testShell(), sessionsDir)

	// The tabs appear before the machine's list answers; the reopen is only
	// finished when the summaries say the shells are live. Waiting for the
	// tabs alone reads a list that still has them as offers.
	drainFor(t, w, func() bool {
		if w.split == nil {
			return false
		}
		for _, id := range []string{"s1", "s2"} {
			if w.tabOf(machineLocal, id) == nil {
				return false
			}
			sum, ok := w.summaryOf(machineLocal, id)
			if !ok || !sum.Alive || sum.Recoverable {
				return false
			}
		}
		return true
	})

	if n := liveCount(f); n != 2 {
		t.Fatalf("the start opened %d shells, want the two the layout named", n)
	}
	for _, id := range []string{"s1", "s2"} {
		sum, ok := w.summaryOf(machineLocal, id)
		if !ok || !sum.Alive || sum.Recoverable {
			t.Fatalf("the shell %s = %+v, want a live shell under the saved id", id, sum)
		}
	}
	if w.split == nil || w.split.side != true || math.Abs(float64(w.split.pct-40)) > 0.01 {
		t.Fatalf("the restored split = %+v, want the saved one", w.split)
	}
	if got := w.activeTab(); got == nil || got.id != "s2" {
		t.Fatalf("the tab on screen = %+v, want the saved s2", got)
	}
}

func TestASplitWaitsForThePaneThatHasToBeReopened(t *testing.T) {
	sessionsDir := t.TempDir()
	const gone = "s42"
	now := time.Now().Add(-time.Hour)
	manifest := map[string]any{
		"version": 1,
		"records": []sessionpkg.Record{{
			ID: gone, Cwd: sessionsDir, Shell: testShell(), Title: "the old pane",
			Cols: 80, Rows: 24, CreatedAt: now, SeenAt: now,
		}},
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	sessionsFile := filepath.Join(sessionsDir, "sessions.json")
	if err := os.WriteFile(sessionsFile, data, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	f := newFleetKeepingSessions(ctx, log.New(io.Discard, "", 0), sessionsFile)
	t.Cleanup(func() {
		f.Hub().Manager().Shutdown()
		f.Close()
	})
	if _, err := f.Hub().Create("s1", 80, 24, sessionsDir, testShell(), ""); err != nil {
		t.Fatalf("create s1: %v", err)
	}

	layout := &settings.Layout{
		Tabs: []settings.LayoutTab{
			{Session: "s1"},
			{Session: gone},
		},
		Active: &settings.LayoutTab{Session: "s1"},
		Trees: []settings.LayoutTree{{
			Split: &settings.LayoutSplit{
				Side: false,
				Pct:  55,
				A:    &settings.LayoutSplit{Session: "s1"},
				B:    &settings.LayoutSplit{Session: gone},
			},
			Focus: "s1",
		}},
	}
	store, settingsDir := storeWithLayout(t, layout)
	w := newWindow(f, store, testShell(), sessionsDir)

	var row sessionEntry
	drainFor(t, w, func() bool {
		for _, e := range w.sessionEntries() {
			if e.session == gone {
				row = e
				return true
			}
		}
		return false
	})
	if w.split != nil {
		t.Fatalf("a split was drawn from half its panes: %+v", w.split)
	}
	if row.recoverable != true {
		t.Fatalf("the pane to reopen is not offered as a row: %+v", row)
	}

	row.pick()
	drainFor(t, w, func() bool {
		return w.split != nil && w.tabOf(machineLocal, gone) != nil
	})

	if len(w.order) != 2 {
		t.Fatalf("the strip holds %d tabs after the reopen, want two", len(w.order))
	}
	if w.split.side || math.Abs(float64(w.split.pct-55)) > 0.01 {
		t.Fatalf("the restored split = side %t pct %.1f, want stacked at 55%%", w.split.side, w.split.pct)
	}
	for _, tb := range []*tab{w.tabOf(machineLocal, "s1"), w.tabOf(machineLocal, gone)} {
		if tb == nil || tb.ws != w.ws {
			t.Fatalf("a pane of the restored split does not belong to the workspace on screen: %+v", tb)
		}
	}

	// The layout that is written now names the shell under the id it kept.
	w.saveLayoutNow()
	got := settings.Load(settingsDir).Layout
	if got == nil || len(got.Trees) != 1 {
		t.Fatalf("saved layout = %+v, want the one split", got)
	}
	if leaf := got.Trees[0].Split.B; leaf == nil || leaf.Session != gone {
		t.Fatalf("the saved second pane = %+v, want the reopened shell's id", leaf)
	}
}
