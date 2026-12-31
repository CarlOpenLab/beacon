package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/CarlOpenLab/beacon/internal/protocol"
	"github.com/CarlOpenLab/beacon/locales"
)

func TestFindTerminalOutput(t *testing.T) {
	w, _ := newTestShellWindow(t, "one")
	tb := w.activeTab()
	tb.term = fedTerminal(t, "before needle\r\nsecond needle\r\n")
	defer tb.term.Close()
	tt := ui.NewTester(func(c *ui.Context) {
		w.runShortcuts(c)
		w.paneCard(c, paletteFor(c), tb, true, nil, false)
	}, 540, 320)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Frame()
	tt.Type("needle")
	tt.Frame()
	tt.Frame()
	if result := tb.term.SearchStatus(); result.Total != 2 || result.Selected != 1 {
		t.Fatalf("find = %+v, field=%+v, screen=%v", result, tb.find, tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tb.term.SearchStatus().Selected != 2 {
		t.Fatal("Enter did not move to the next result")
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Frame()
	if tb.term.SearchStatus().Selected != 1 {
		t.Fatal("Shift+Enter did not move to the previous result")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tb.find != nil || tb.term.SearchStatus().Text != "" {
		t.Fatal("Escape left the field or highlighting active")
	}
}

func TestLastCommandStatus(t *testing.T) {
	w, _ := newTestShellWindow(t, "one")
	w.activeTab().alive = true
	w.live = []protocol.Summary{{SessionID: "s1", Alive: true, HasExit: true, ExitCode: 17}}
	if !drawNav(t, w).HasText(locales.CommandFailed(17)) {
		t.Fatal("missing last command failure")
	}
	w.live[0].ExitCode = 0
	fields := w.inspectFields()
	if last := fields[len(fields)-1]; last.label != locales.InspectCommandExit() || last.value != "0" {
		t.Fatalf("reported success = %+v", last)
	}
	w.live[0].HasExit = false
	w.live[0].ExitCode = 17
	if drawNav(t, w).HasText(locales.CommandFailed(17)) || len(w.inspectFields()) == len(fields) {
		t.Fatal("unreported command showed the previous result")
	}
}
