package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/CarlOpenLab/beacon/internal/uitokens"
	"github.com/CarlOpenLab/beacon/locales"
)

type terminalFind struct {
	text  string
	focus bool
}

func (w *window) startFind() {
	tb := w.activeTab()
	if tb == nil || tb.term == nil {
		return
	}
	if tb.find == nil {
		tb.find = &terminalFind{}
	}
	tb.find.focus = true
	w.invalidate()
}

var (
	findUp   = lucide(`<path d="m6 15 6-6 6 6"/>`)
	findDown = lucide(`<path d="m6 9 6 6 6-6"/>`)
)

func (tb *tab) findBar(c *ui.Context, pal *uitokens.Palette) bool {
	f := tb.find
	closed := false
	bar := ui.Row(c).Absolute().Right(10).Top(8).Height(34).Width(310).MaxWidthPercent(96).
		AlignItems(ui.Center).Gap(3).PaddingX(6).Radius(8).Background(pal.Card)
	raised(bar, pal)
	bar.Children(func() {
		ui.Icon(c, iconSearch).Size(14, 14).TextColor(pal.TextMuted)
		before := f.text
		in := ui.TextInput(c, &f.text).Grow(1).MinWidth(0).Height(24).FontSize(12).
			Placeholder(locales.TerminalFind()).Label(locales.TerminalFind())
		if f.focus {
			in.Focus().SetTextSelection(0, len([]rune(f.text)))
			f.focus = false
		}
		if before != f.text {
			tb.term.Search(f.text)
		}
		status := tb.term.SearchStatus()
		if f.text != "" {
			ui.Text(c, fmt.Sprintf("%d/%d", status.Selected, status.Total)).FontSize(11).TextColor(pal.TextMuted)
		}
		prev := iconButton(c, findUp, locales.FindPrevious(), 22).KeepFocus()
		next := iconButton(c, findDown, locales.FindNext(), 22).KeepFocus()
		close := iconButton(c, iconClose, locales.FindClose(), 22)
		switch {
		case close.Clicked() || in.Shortcut(0, ui.KeyEscape):
			tb.term.EndSearch()
			tb.find = nil
			closed = true
		case prev.Clicked() || in.Shortcut(ui.Shift, ui.KeyEnter):
			tb.term.SearchPrevious()
		case next.Clicked() || in.Submitted():
			tb.term.SearchNext()
		}
	})
	return closed
}
