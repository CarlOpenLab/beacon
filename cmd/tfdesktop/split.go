package main

// The body's split tree: the shells on screen when there is more than one of
// them, with a divider the pointer drags between the panes.
//
// A split starts from the pane on screen — ⌘D puts a second shell beside it,
// ⌘⇧D above or below it — and the new shell is an ordinary tab: it keeps
// running when its pane closes, and the sidebar lists it like any other. The
// tree is the window's own view of its tabs, so the sidebar stays the roster
// and the panes stay what is on screen.
//
// The focused leaf is the pane the window acts on: the keyboard types into it,
// its header names it, and ⌘W closes it. It is nil only while the body is not
// split at all, which is the ordinary single-pane case.

import (
	"github.com/egoist/mygo/ui"

	"github.com/CarlOpenLab/beacon/internal/uitokens"
)

// workspace is one tab's layout of terminals: its split tree, the pane that had
// the keyboard when it was last on screen, and whether that pane was zoomed. A
// standalone tab has no workspace; a split's panes share one. Switching tabs
// puts the layout away and brings another back, which is what stops a tab pick
// from rearranging the split behind it.
type workspace struct {
	split  *splitNode
	focus  *splitNode
	zoomed bool
}

// splitNode is one leaf or one branch of the split tree. A leaf holds a tab; a
// branch holds two children and how the room between them is shared.
type splitNode struct {
	// tab is the shell a leaf shows. It is nil on a branch, which is what tells
	// the two apart.
	tab *tab

	// side is true when a branch's children sit beside each other (⌘D) and
	// false when one is above the other (⌘⇧D).
	side bool
	// pct is the percentage of the room the first child takes, 0 to 100, which
	// the divider between the panes drags.
	pct float32

	// box is the branch's own room, bound where the branch draws, so that a
	// drag of its divider turns pixels into a share of the room it divides
	// rather than of the divider's 8-pixel width.
	box ui.Handle

	a, b *splitNode
}

// splitHalf is the room a new split gives each side: the divider starts in the
// middle and moves from there.
const splitHalf = float32(50)

// leaf reports whether the node is a leaf — the end of a branch, holding a tab.
func (n *splitNode) leaf() bool { return n != nil && n.tab != nil }

// firstLeaf is the leaf a subtree starts at: the one a pane closing leaves the
// focus on when the pane that had it is gone.
func (n *splitNode) firstLeaf() *splitNode {
	for n != nil && n.tab == nil {
		if n.a != nil {
			n = n.a
		} else {
			n = n.b
		}
	}
	return n
}

// lastLeaf is the leaf a subtree ends at, the mirror of firstLeaf.
func (n *splitNode) lastLeaf() *splitNode {
	for n != nil && n.tab == nil {
		if n.b != nil {
			n = n.b
		} else {
			n = n.a
		}
	}
	return n
}

// count is how many panes the subtree holds.
func (n *splitNode) count() int {
	if n == nil {
		return 0
	}
	if n.tab != nil {
		return 1
	}
	return n.a.count() + n.b.count()
}

// splitFocused splits the pane on screen in two, with a fresh shell on the far
// side of the new divider. side is true for panes beside each other (⌘D) and
// false for one above the other (⌘⇧D).
//
// The new shell is made on the machine of the shell being split — splitting a
// shell on another machine gives another shell there — and opens where that
// shell stands, which the far hub answers from the `from` the create carries.
func (w *window) splitFocused(side bool) {
	on := w.activeTab()
	if on == nil {
		return
	}
	machine := on.machine
	if machine == "" {
		machine = machineLocal
	}
	var fresh *tab
	if machine == machineLocal {
		fresh = w.startLocalTab()
	} else {
		fresh = w.startTabOn(machine)
	}
	if fresh == nil {
		return
	}
	leaf := &splitNode{tab: fresh}
	w.zoomed = false
	w.insertSplit(on, leaf, side)
	w.focusSplit(leaf)
}

// insertSplit puts leaf beside the pane on screen, turning that pane into a
// branch of the two. on is the shell the body was showing before leaf's tab was
// opened: opening a tab makes it the selected one, so with no split yet the
// pane to divide has to be named from before that happened. side is true for
// panes beside each other (⌘D) and false for one above the other (⌘⇧D).
func (w *window) insertSplit(on *tab, leaf *splitNode, side bool) {
	if !leaf.leaf() {
		return
	}
	ws := w.ws
	if on != nil && on.ws != nil && on.ws != ws {
		// The tab being split belongs to a workspace that is not loaded: bring
		// it back first, so the new pane joins that layout and not another.
		w.enterWorkspace(on.ws, on)
		ws = on.ws
	}
	if ws == nil {
		if on == nil {
			return
		}
		if w.split == nil {
			// The first split of a standalone tab starts the workspace: the tab
			// itself becomes the first pane, and the fresh shell the second.
			at := &splitNode{tab: on}
			w.split, w.focus = at, at
		}
		// A split built without a workspace is adopted as one, so the panes
		// know which layout they belong to from here on.
		ws = &workspace{split: w.split, focus: w.focus}
		w.ws = ws
		for _, tb := range workspaceLeaves(ws) {
			tb.ws = ws
		}
	} else if on != nil && on.ws == nil {
		on.ws = ws
	}
	at := w.focus
	if at == nil || !at.leaf() {
		at = w.split.firstLeaf()
	}
	if at == nil {
		return
	}
	leaf.tab.ws = ws
	w.split = replaceSplit(w.split, at, &splitNode{side: side, pct: splitHalf, a: at, b: leaf})
	w.focus = leaf
	w.zoomed = false
	ws.split, ws.focus, ws.zoomed = w.split, w.focus, false
	w.noteLayout()
}

// closeTabOnScreen closes the tab that has the keyboard: ⌘W and the card's ×
// both do it, whether the tab is a lone pane or one of a split. Closing is
// ending: the tab leaves the strip, its pane leaves the layout, and the shell
// behind it is ended on its machine.
func (w *window) closeTabOnScreen() {
	if w.split != nil && w.focus != nil && w.focus.leaf() {
		w.closeTab(w.focus.tab)
		return
	}
	if tb := w.activeTab(); tb != nil {
		w.closeTab(tb)
	}
}

// collapseLeaf takes a leaf out of the tree, replacing the branch that held it
// with the leaf's sibling. settle decides whether a tree left with one pane
// goes back to being the whole body right away: a caller that is about to
// change the tab set waits, because selecting the pane that is left would name
// a strip index that is about to move.
func (w *window) collapseLeaf(n *splitNode, settle bool) {
	if w.split == nil || !n.leaf() {
		return
	}
	if n.tab != nil {
		n.tab.ws = nil
	}
	if w.split == n {
		if w.ws != nil {
			w.ws.split, w.ws.focus, w.ws.zoomed = nil, nil, false
			w.ws = nil
		}
		w.split, w.focus = nil, nil
		return
	}
	parent := w.parentOf(n)
	if parent == nil {
		return
	}
	sibling := parent.a
	if sibling == n {
		sibling = parent.b
	}
	w.split = replaceSplit(w.split, parent, sibling)
	if w.focus == n {
		w.focus = sibling.firstLeaf()
	}
	if w.ws != nil {
		w.ws.split, w.ws.focus = w.split, w.focus
	}
	if settle {
		w.settleSplit()
	}
	w.noteLayout()
}

// workspaceLeaves are a workspace's panes, in the order the body draws them.
func workspaceLeaves(ws *workspace) []*tab {
	if ws == nil || ws.split == nil {
		return nil
	}
	var out []*tab
	var walk func(*splitNode)
	walk = func(n *splitNode) {
		if n == nil {
			return
		}
		if n.tab != nil {
			out = append(out, n.tab)
			return
		}
		walk(n.a)
		walk(n.b)
	}
	walk(ws.split)
	return out
}

// leaveWorkspace puts the layout on screen away, keeping it whole: its tree and
// the pane with the keyboard are saved, and the body goes back to one tab. A
// person switching to another tab is leaving a workspace, not closing one.
func (w *window) leaveWorkspace() {
	if w.ws != nil {
		w.ws.split, w.ws.focus, w.ws.zoomed = w.split, w.focus, w.zoomed
	}
	w.ws = nil
	w.split, w.focus, w.zoomed = nil, nil, false
}

// enterWorkspace brings a workspace back, with tb's pane in front. The layout
// is the one it was left with, not a new split of whichever tab was picked.
func (w *window) enterWorkspace(ws *workspace, tb *tab) {
	if ws == nil {
		w.selectTabRaw(tb)
		return
	}
	if w.ws != ws {
		w.leaveWorkspace()
		w.ws = ws
		w.split, w.focus, w.zoomed = ws.split, ws.focus, ws.zoomed
	}
	if n := w.leafOf(tb); n != nil {
		w.focus = n
		ws.focus = n
	}
	w.selectTabRaw(tb)
}

// settleSplit puts the window back to one pane when the split tree has been
// whittled down to a single leaf: a tree of one pane is the ordinary body, and
// keeping it would leave two ways to say what is on screen.
func (w *window) settleSplit() {
	if w.split == nil || !w.split.leaf() {
		return
	}
	tb := w.split.tab
	if w.ws != nil {
		w.ws.split, w.ws.focus, w.ws.zoomed = nil, nil, false
		w.ws = nil
	}
	w.split, w.focus, w.zoomed = nil, nil, false
	if tb != nil {
		tb.ws = nil
		w.selectTabRaw(tb)
	}
}

// syncSplit re-points the window at the focused pane after the tab set changed:
// the strip's selection follows the pane on screen, and a tree left with one
// pane goes back to being the whole body.
func (w *window) syncSplit() {
	w.settleSplit()
	if w.split != nil && w.focus != nil && w.focus.tab != nil {
		if w.ws != nil {
			w.ws.split, w.ws.focus = w.split, w.focus
		}
		w.selectTabRaw(w.focus.tab)
	}
}

// focusSplit makes a leaf the pane on screen: the one the composer types into
// and the header describes. The strip follows it, because a strip that
// highlights a shell nobody is looking at is a strip that lies.
func (w *window) focusSplit(n *splitNode) {
	if !n.leaf() {
		return
	}
	w.focus = n
	if w.ws != nil {
		w.ws.focus = n
	}
	w.selectTabRaw(n.tab)
}

// leafOf is the leaf showing a tab, or nil when the tree has no such pane.
func (w *window) leafOf(tb *tab) *splitNode {
	if w.split == nil || tb == nil {
		return nil
	}
	var walk func(*splitNode) *splitNode
	walk = func(n *splitNode) *splitNode {
		if n == nil {
			return nil
		}
		if n.tab == tb {
			return n
		}
		if found := walk(n.a); found != nil {
			return found
		}
		return walk(n.b)
	}
	return walk(w.split)
}

// detachTab takes a tab out of its workspace's layout, whether that workspace is
// the one on screen or one put away. The tab itself is left to its caller: this
// is the layout edit, not the close. closeTab ends the session first; the
// cleanup paths call removeTab when there is nothing left to end.
func (w *window) detachTab(tb *tab) {
	if tb == nil || tb.ws == nil {
		return
	}
	ws := tb.ws
	if w.ws == ws {
		if n := w.leafOf(tb); n != nil {
			w.collapseLeaf(n, false)
		}
		tb.ws = nil
		return
	}
	n := leafOfWorkspace(ws, tb)
	if n != nil {
		ws.split = removeLeaf(ws.split, n)
		if ws.split == nil || ws.split.leaf() {
			if ws.split != nil && ws.split.tab != nil {
				ws.split.tab.ws = nil
			}
			ws.split, ws.focus, ws.zoomed = nil, nil, false
		} else if ws.focus == n {
			ws.focus = ws.split.firstLeaf()
		}
	}
	tb.ws = nil
}

// leafOfWorkspace is the leaf showing tb in a workspace, or nil.
func leafOfWorkspace(ws *workspace, tb *tab) *splitNode {
	if ws == nil || ws.split == nil || tb == nil {
		return nil
	}
	var walk func(*splitNode) *splitNode
	walk = func(n *splitNode) *splitNode {
		if n == nil {
			return nil
		}
		if n.tab == tb {
			return n
		}
		if found := walk(n.a); found != nil {
			return found
		}
		return walk(n.b)
	}
	return walk(ws.split)
}

// removeLeaf returns the tree without target: the branch that held it becomes
// its sibling, and a tree that was only target is nil.
func removeLeaf(root, target *splitNode) *splitNode {
	if root == nil || root == target {
		return nil
	}
	if root.leaf() {
		return root
	}
	root.a = removeLeaf(root.a, target)
	root.b = removeLeaf(root.b, target)
	if root.a == nil {
		return root.b
	}
	if root.b == nil {
		return root.a
	}
	return root
}

// parentOf is the branch holding a node, or nil for the root.
func (w *window) parentOf(n *splitNode) *splitNode {
	var walk func(*splitNode) *splitNode
	walk = func(nd *splitNode) *splitNode {
		if nd == nil {
			return nil
		}
		if nd.a == n || nd.b == n {
			return nd
		}
		if found := walk(nd.a); found != nil {
			return found
		}
		return walk(nd.b)
	}
	return walk(w.split)
}

// replaceSplit swaps one node of a tree for another and returns the new root.
func replaceSplit(root, from, to *splitNode) *splitNode {
	if root == from {
		return to
	}
	if root == nil {
		return nil
	}
	root.a = replaceSplit(root.a, from, to)
	root.b = replaceSplit(root.b, from, to)
	return root
}

// splitView draws a subtree. A leaf is a shell on its card; a branch is two of
// them with the gap between, which the pointer drags from a grip that shows on
// the hover, and a double click puts back in the middle.
func (w *window) splitView(c *ui.Context, pal *uitokens.Palette, n *splitNode) {
	w.splitViewAt(c, pal, n, true, true)
}

// splitViewAt draws a subtree that may hold the window's top-right corner, and
// says so to the pane that does: its card header keeps the room the window's
// controls take there on Windows and Linux. top and right say whether this
// subtree reaches the window's top edge and its right edge.
func (w *window) splitViewAt(c *ui.Context, pal *uitokens.Palette, n *splitNode, top, right bool) {
	if n == nil {
		return
	}
	if n.leaf() {
		w.paneCard(c, pal, n.tab, n == w.focus, func() { w.focusSplit(n) }, top && right)
		return
	}
	pct := n.pct
	if pct <= 0 || pct >= 100 {
		pct = 50
	}
	box := ui.Row(c)
	if !n.side {
		box = ui.Column(c)
	}
	box = box.Fill().MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Bind(&n.box)
	box.Children(func() {
		first := ui.Column(c).Grow(pct).Basis(0).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
		first.Children(func() {
			// The left of a split does not reach the window's right edge, and
			// the top of a stacked one is the one that reaches its top.
			w.splitViewAt(c, pal, n.a, top, right && !n.side)
		})
		w.splitGap(c, pal, n, pct)
		second := ui.Column(c).Grow(100 - pct).Basis(0).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
		second.Children(func() {
			w.splitViewAt(c, pal, n.b, top && n.side, right)
		})
	})
}

// splitGap is the room between two panes, which a drag moves: a gap wide enough
// to see, and the grip that shows while the pointer is in it.
func (w *window) splitGap(c *ui.Context, pal *uitokens.Palette, n *splitNode, pct float32) {
	d := ui.Box(c).Shrink(0)
	if n.side {
		d.Width(uitokens.PaneGap).Cursor(ui.CursorResizeColumn)
	} else {
		d.Height(uitokens.PaneGap).Cursor(ui.CursorResizeRow)
	}
	hovered := d.Hovered() || d.Pressed()
	if hovered {
		// A short grip, so the gap shows it moves.
		d.Draw(func(p *ui.Painter, r ui.Rect) {
			if n.side {
				p.Fill(ui.Rect{X: r.X + r.W/2 - 1.5, Y: r.Y + r.H/2 - 18, W: 3, H: 36}, pal.TextFaint.Alpha(0.7), 1.5)
			} else {
				p.Fill(ui.Rect{X: r.X + r.W/2 - 18, Y: r.Y + r.H/2 - 1.5, W: 36, H: 3}, pal.TextFaint.Alpha(0.7), 1.5)
			}
		})
	}
	if dx, dy, ok := d.Dragged(); ok {
		// The share is of the branch's room, not of the gap: a pixel of travel
		// is one pixel of the panes, or the divider would jump to its limit as
		// soon as the pointer moved.
		b := n.box.Bounds(c)
		size, delta := b.W, dx
		if !n.side {
			size, delta = b.H, dy
		}
		if size > 0 {
			n.pct = min(max(pct+delta/size*100, 12), 88)
			w.noteLayout()
		}
	}
	if d.DoubleClicked() {
		n.pct = 50
	}
}

// cyclePane moves the focus to the next or previous pane of the split, in the
// order the body draws them: ⌘] and ⌘[.
func (w *window) cyclePane(delta int) {
	leaves := w.workspaceLeaves()
	if len(leaves) < 2 {
		return
	}
	cur := w.activeTab()
	at := -1
	for i, tb := range leaves {
		if tb == cur {
			at = i
			break
		}
	}
	if at < 0 {
		return
	}
	next := (at + delta + len(leaves)) % len(leaves)
	if n := w.leafOf(leaves[next]); n != nil {
		w.focusSplit(n)
	}
}

// zoomFocused fills the body with the focused pane, and puts the split back on
// the next press: ⌘⇧↩. It is a view of the split, not another layout.
func (w *window) zoomFocused() {
	if w.split == nil {
		return
	}
	w.zoomed = !w.zoomed
	if w.ws != nil {
		w.ws.zoomed = w.zoomed
	}
	w.noteLayout()
	w.invalidate()
}

// focusDirection moves the focus to the nearest pane that lies in a direction,
// walking up the tree until a branch divides that way: ⌘⌥ arrows.
func (w *window) focusDirection(dir string) {
	leaf := w.focus
	if w.split == nil || leaf == nil {
		return
	}
	horizontal := dir == "left" || dir == "right"
	// forward is the side of a division the direction points at: right and down
	// are the second child, left and up the first.
	forward := dir == "right" || dir == "down"
	for n := leaf; ; {
		parent := w.parentOf(n)
		if parent == nil {
			return
		}
		if parent.side == horizontal {
			inFirst := w.contains(parent.a, leaf)
			// The leaf is on the near side of this division: the pane the
			// direction points at is the sibling's.
			if inFirst == forward {
				var target *splitNode
				if forward {
					target = parent.b.firstLeaf()
				} else {
					target = parent.a.lastLeaf()
				}
				if target != nil {
					w.focusSplit(target)
					return
				}
			}
		}
		n = parent
	}
}

// contains reports whether a leaf is inside a subtree.
func (w *window) contains(n, leaf *splitNode) bool {
	if n == nil || leaf == nil {
		return false
	}
	if n == leaf {
		return true
	}
	return w.contains(n.a, leaf) || w.contains(n.b, leaf)
}
