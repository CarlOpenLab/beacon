package main

// The window's arrangement, written down beside its settings: the strip's
// order, the tab that was on screen, and the split trees that grouped some of
// them. The shells themselves are the hub's; what is saved here is the one
// window's view of them, which is why it lives in this window's settings and
// not in the fleet.
//
// A restart takes the shells with it, so a start has rows to reopen rather than
// tabs to attach. The layout is not thrown away for that: a tree is put back
// when every pane it names has a tab again, which happens as the person
// reopens the rows. This is the difference between "the shells come back" and
// "the shells come back where they were".

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/CarlOpenLab/beacon/internal/diag"
	"github.com/CarlOpenLab/beacon/internal/settings"
)

// layoutSaveQuiet is how long the window waits before writing the arrangement:
// long enough that a divider drag is one write rather than one per frame, short
// enough that a change followed by a quit is not lost. The write itself is the
// same atomic replace the settings use.
const layoutSaveQuiet = 500 * time.Millisecond

// layoutKey is how a tab is named in the settings file. This machine is the
// empty string, which keeps the common file readable and does not tie it to
// the constant the window uses in memory.
func layoutKey(machine, session string) string {
	if machine == machineLocal {
		machine = ""
	}
	return machine + "\x00" + session
}

// tabForLayout finds the tab named by a saved entry. An empty machine is this
// machine's.
func (w *window) tabForLayout(machine, session string) *tab {
	if machine == "" {
		machine = machineLocal
	}
	return w.tabOf(machine, session)
}

func (w *window) noteLayout() {
	w.layoutDirty = true
}

// hasNamedTabs reports whether any tab has been named by the hub. A tab opened
// for a create is unnamed for a moment, and saving during that moment would
// drop it from the strip it is about to join.
func (w *window) hasNamedTabs() bool {
	for _, tb := range w.tabs {
		if tb != nil && tb.id != "" {
			return true
		}
	}
	return false
}

// autoReopen asks for the shells the saved layout names, for a person who
// chose that over picking the rows themselves. Only the layout's shells are
// opened: the manifest may hold fifty, and a start that opened all of them
// would be a machine making shells nobody asked for. Each is opened under the
// id it had, so the tab, the tree and the strip all name the same shell.
func (w *window) autoReopen() {
	if w.autoReopened || w.savedLayout == nil || w.store == nil || !w.store.Get().AutoReopen {
		return
	}
	if len(w.live) == 0 {
		// An empty list is not an answer yet: wait for the one that names the
		// shells, or a machine whose own link is still coming up would never
		// reopen anything.
		return
	}
	w.autoReopened = true
	for _, lt := range w.savedLayout.Tabs {
		machine := lt.Machine
		if machine == "" {
			machine = machineLocal
		}
		if w.tabOf(machine, lt.Session) != nil {
			continue
		}
		sum, ok := w.summaryOf(machine, lt.Session)
		if !ok || !sum.Recoverable {
			continue
		}
		w.reopenSession(machine, lt.Session)
	}
}

// restoreLayout puts back what the last run left, as far as it can be put back
// today: the strip's order, the split trees whose panes are all here, and the
// tab that was on screen. It is safe to call after every list and every shell
// that comes back; each part applies once, and the trees wait for their panes.
func (w *window) restoreLayout() {
	if w.savedLayout == nil {
		return
	}
	w.restoreOrder(w.savedLayout)
	w.restoreTrees(w.savedLayout)
	w.restoreActive(w.savedLayout)
}

// restoreOrder puts the tabs the file names into the order it names them,
// leaving tabs it does not know at the end in the order they were opened. It
// runs after every list, so a shell reopened later still lands in the place the
// strip had for it; a tab cannot be dragged in this strip, so there is no
// person's arrangement to overwrite.
func (w *window) restoreOrder(saved *settings.Layout) {
	if len(saved.Tabs) == 0 || len(w.order) < 2 {
		return
	}
	byKey := make(map[*tab]int, len(w.order))
	for _, key := range w.order {
		if tb := w.tabs[key]; tb != nil {
			byKey[tb] = key
		}
	}
	desired := make([]int, 0, len(w.order))
	seen := make(map[int]bool, len(w.order))
	for _, lt := range saved.Tabs {
		tb := w.tabForLayout(lt.Machine, lt.Session)
		if tb == nil {
			continue
		}
		key, ok := byKey[tb]
		if !ok || seen[key] {
			continue
		}
		desired = append(desired, key)
		seen[key] = true
	}
	for _, key := range w.order {
		if !seen[key] {
			desired = append(desired, key)
		}
	}
	if len(desired) != len(w.order) {
		return
	}
	same := true
	for i := range desired {
		if desired[i] != w.order[i] {
			same = false
			break
		}
	}
	if same {
		return
	}
	on := w.activeTab()
	w.order = desired
	for i, key := range w.order {
		if w.tabs[key] == on {
			w.selected = i
			break
		}
	}
	w.noteLayout()
}

// restoreTrees puts back each split whose every pane has a tab again. A tree
// whose panes are only partly back waits: a split drawn from half its shells
// would move the panes it does have, and the last reopen completes it anyway.
func (w *window) restoreTrees(saved *settings.Layout) {
	for i, tree := range saved.Trees {
		if i < len(w.treeDone) && w.treeDone[i] {
			continue
		}
		if tree.Split == nil {
			w.treeDone[i] = true
			continue
		}
		leaves := map[*tab]*splitNode{}
		complete := true
		treeMachine := ""
		var build func(*settings.LayoutSplit) *splitNode
		build = func(ls *settings.LayoutSplit) *splitNode {
			if ls == nil || !complete {
				return nil
			}
			if ls.Session != "" {
				tb := w.tabForLayout(ls.Machine, ls.Session)
				if tb == nil {
					complete = false
					return nil
				}
				if len(leaves) == 0 {
					treeMachine = tb.machine
				}
				n := &splitNode{tab: tb}
				leaves[tb] = n
				return n
			}
			a, b := build(ls.A), build(ls.B)
			if !complete || a == nil || b == nil {
				complete = false
				return nil
			}
			pct := ls.Pct
			if pct <= 0 || pct >= 100 {
				pct = splitHalf
			}
			return &splitNode{side: ls.Side, pct: pct, a: a, b: b}
		}
		root := build(tree.Split)
		if !complete || root == nil || root.leaf() {
			continue
		}
		// A pane the person has since put in another split is not taken back:
		// the saved tree was the last run's idea, and this window has a newer
		// one. The tree is retired rather than fighting the arrangement on
		// screen.
		stale := false
		for tb := range leaves {
			if tb.ws != nil {
				stale = true
				break
			}
		}
		if stale {
			w.treeDone[i] = true
			continue
		}
		ws := &workspace{split: root, zoomed: tree.Zoomed}
		focus := root.firstLeaf()
		for tb, n := range leaves {
			tb.ws = ws
			if tree.Focus != "" && tb.id == tree.Focus && tb.machine == treeMachine {
				focus = n
			}
		}
		ws.focus = focus
		// A tree is put back on screen only when the tab it belongs to is the
		// one already on screen; another tree may be the window's own. Two
		// splits cannot both be the body.
		if on := w.activeTab(); on != nil && w.ws == nil {
			if leaves[on] != nil {
				w.ws, w.split, w.focus, w.zoomed = ws, root, focus, tree.Zoomed
			}
		}
		w.treeDone[i] = true
		w.noteLayout()
	}
}

// restoreActive puts the tab that was on screen back on screen, once, on the
// first list that names it. A later reopen does not jump the window to itself:
// the person picked that row, and the pick is what they are looking at.
func (w *window) restoreActive(saved *settings.Layout) {
	if w.layoutActive {
		return
	}
	if saved.Active == nil {
		w.layoutActive = true
		return
	}
	tb := w.tabForLayout(saved.Active.Machine, saved.Active.Session)
	if tb == nil {
		// The list may still be arriving; the next one asks again. A layout
		// whose tab never comes back leaves the choice where the window made
		// it — the first shell — which is the honest answer for a shell that
		// is not here.
		return
	}
	w.layoutActive = true
	w.selectTab(tb)
}

// layoutSnapshot is the arrangement as it stands, or nil when there is nothing
// to remember. Unnamed tabs are left out: they have no session to be put back
// by, and saving one would name a shell that does not exist.
func (w *window) layoutSnapshot() *settings.Layout {
	out := &settings.Layout{}
	for _, key := range w.order {
		tb := w.tabs[key]
		if tb == nil || tb.id == "" {
			continue
		}
		entry := settings.LayoutTab{Machine: layoutMachine(tb.machine), Session: tb.id}
		out.Tabs = append(out.Tabs, entry)
		if tb == w.activeTab() {
			active := entry
			out.Active = &active
		}
	}
	if len(out.Tabs) == 0 {
		return nil
	}
	done := map[*workspace]bool{}
	addTree := func(ws *workspace) {
		if ws == nil || ws.split == nil || done[ws] || ws.split.count() < 2 {
			return
		}
		split, ok := layoutSplitOf(ws.split)
		if !ok {
			return
		}
		focus := ""
		if ws.focus != nil && ws.focus.leaf() && ws.focus.tab != nil {
			focus = ws.focus.tab.id
		}
		out.Trees = append(out.Trees, settings.LayoutTree{Split: split, Focus: focus, Zoomed: ws.zoomed})
		done[ws] = true
	}
	for _, key := range w.order {
		if tb := w.tabs[key]; tb != nil {
			addTree(tb.ws)
		}
	}
	addTree(w.ws)
	return out
}

// layoutMachine is how a tab's machine is written: this machine as the empty
// string.
func layoutMachine(machine string) string {
	if machine == machineLocal {
		return ""
	}
	return machine
}

// layoutSplitOf writes a split tree, refusing one that holds a tab the hub has
// not named: a tree with a hole in it cannot be put back, and saving half of it
// would put the other half in a place the person never chose.
func layoutSplitOf(n *splitNode) (*settings.LayoutSplit, bool) {
	if n == nil {
		return nil, false
	}
	if n.leaf() {
		if n.tab == nil || n.tab.id == "" {
			return nil, false
		}
		return &settings.LayoutSplit{
			Machine: layoutMachine(n.tab.machine),
			Session: n.tab.id,
		}, true
	}
	a, ok := layoutSplitOf(n.a)
	if !ok {
		return nil, false
	}
	b, ok := layoutSplitOf(n.b)
	if !ok {
		return nil, false
	}
	pct := n.pct
	if pct <= 0 || pct >= 100 {
		pct = splitHalf
	}
	return &settings.LayoutSplit{Side: n.side, Pct: pct, A: a, B: b}, true
}

// flushLayout writes a changed arrangement once the window has been quiet for
// layoutSaveQuiet. It is called from the frame, which is the window's own
// thread — the tabs it reads are that thread's — and asks for another frame
// when the wait has not passed yet, so the last change is not left unwritten.
func (w *window) flushLayout(c *ui.Context) {
	if !w.layoutDirty {
		return
	}
	// A window with no named tab yet has nothing to say about the last run's
	// arrangement: a restart opens with rows to reopen, and writing the empty
	// strip now would erase the very layout those rows are waiting to rejoin.
	// The mark is kept, not cleared: the tab that is being created will ask
	// for another frame when the hub names it.
	if !w.hasNamedTabs() {
		return
	}
	if wait := layoutSaveQuiet - time.Since(w.layoutSavedAt); wait > 0 {
		c.After(wait)
		return
	}
	w.layoutDirty = false
	w.layoutSavedAt = time.Now()
	if w.store == nil {
		return
	}
	snap := w.layoutSnapshot()
	_, err := w.store.Update(func(st *settings.Settings) { st.Layout = snap })
	if err != nil {
		diag.Warnf("app", "layout not saved: %v", err)
	}
}

// saveLayoutNow writes the arrangement without the quiet wait. It is what a
// closing window uses: the frame that would have flushed it is not coming.
func (w *window) saveLayoutNow() {
	if w.store == nil || !w.hasNamedTabs() {
		return
	}
	snap := w.layoutSnapshot()
	if _, err := w.store.Update(func(st *settings.Settings) { st.Layout = snap }); err != nil {
		diag.Warnf("app", "layout not saved on close: %v", err)
	}
	w.layoutDirty = false
}
