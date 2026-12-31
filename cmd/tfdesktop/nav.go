package main

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/CarlOpenLab/beacon/internal/diag"
	"github.com/CarlOpenLab/beacon/internal/protocol"
	"github.com/CarlOpenLab/beacon/internal/tunnel"
	"github.com/CarlOpenLab/beacon/internal/uitokens"
	"github.com/CarlOpenLab/beacon/locales"
)

// The column's measurements: what it is wide, what its panels ask for.
const (
	// sidebarWidth is the browser client's --w-side. The two clients list the
	// same shells in the same order with the same badges, so the column they sit
	// in is the same width too.
	sidebarWidth = 224

	// The room the machines' panel needs before the shells' panel takes the rest
	// of the column, and the least the shells' panel will accept. The line
	// between the panels starts there and is dragged from there.
	minSessionPanel = 140

	// machinePanelBase is the panel's own room: its title row, this machine, the
	// relay, and the note under them.
	machinePanelBase = 120
	// machineRowHeight is what one machine adds to the machines' panel, and
	// machinePanelMost is the most that panel will reserve before the shells take
	// the rest: a long roster scrolls rather than pushing the shells out of the
	// column.
	machineRowHeight = 46
	machinePanelMost = 300

	// heldLineHeight is the room one line of warning under this machine's row
	// takes: the height of an 11pt text line and the gap above it, so the note
	// about shells other clients are driving does not clip.
	heldLineHeight = 18

	// panelButtonSize is the square of the icon buttons in a panel's title row.
	// The strip's are bigger; a panel's title row is a thin thing.
	panelButtonSize = 22
)

// sessionEntry is one row of the 会话 panel: what it is called, what it is, and
// what picking it does. The panel is built from these whether the shells belong
// to this machine or to another one, so the two cases cannot drift apart.
type sessionEntry struct {
	machine string
	session string
	label   string
	meta    string
	// holder is who else holds the shell, for the row's tooltip: it is what
	// says a shell is being driven from elsewhere without opening it.
	holder string
	active bool
	// alive is whether the shell is still running, which is what decides whether
	// the row offers 结束: there is nothing to end once it has exited. An ended
	// shell offers 关闭 instead — its tab is still holding the last output, and
	// closing it is the only thing left to do with the row.
	alive bool
	// recoverable is a row the machine remembers rather than one it is running:
	// the shell a restart took, offered back in the directory it stood in. It is
	// not alive, so it offers no 结束; picking it asks the machine for a shell
	// under the same id instead of attaching to one that no longer exists.
	recoverable bool
	pick        func()
	// end kills the process behind this shell, for every client. It is the row's
	// own action, separate from picking the row and from closing the tab.
	end func()
	// close detaches only this window.
	// Empty for a row that has no tab of this window's; such a row uses end.
	close func()
	// dir is the directory a pane stands in, shown under the workspace's row
	// when the pane's name repeats. Empty for rows that do not draw it.
	dir string
	// cwd is the directory the row's path line shows, and branch is the
	// checkout HEAD names there. createdAt and endedAt bound the run time the
	// row shows at its right edge.
	cwd       string
	branch    string
	createdAt time.Time
	endedAt   time.Time
	// panes are the terminals behind a split's one row, in the order the body
	// draws them. Empty for an ordinary session.
	panes []sessionEntry

	// What the shell is doing, as the daemon last said: the five states, whether
	// the user has looked at it since, what the program said about it, and when
	// the state began. The zero value is a shell the list has not described.
	failure string
	status  string
	unread  bool
	message string
	kind    string
	// app is the stable program identifier the winning 7501 record belongs to,
	// shown in the tooltip: an identifier for grouping, not a label.
	app      string
	progress int
	since    int64
}

// withSummary fills a row from a session summary: what the shell is doing, and
// the facts the row's path, branch and run time lines are read from.
func (e sessionEntry) withSummary(sum protocol.Summary) sessionEntry {
	e.status, e.unread, e.message, e.kind, e.progress, e.since =
		sum.Status, sum.Unread, sum.Message, sum.Kind, sum.Progress, sum.Since
	e.app = sum.App
	if sum.HasExit && sum.ExitCode != 0 {
		e.failure = locales.CommandFailed(sum.ExitCode)
	}
	e.recoverable = sum.Recoverable
	return e.withFacts(sum)
}

// withFacts fills only the row's identity: where it stands and how long it has
// run. A workspace keeps its aggregate status while taking them from its first
// pane.
func (e sessionEntry) withFacts(sum protocol.Summary) sessionEntry {
	if sum.Cwd != "" {
		e.cwd = sum.Cwd
	}
	e.branch = sum.Branch
	if t, err := time.Parse(time.RFC3339Nano, sum.CreatedAt); err == nil {
		e.createdAt = t
	}
	if t, err := time.Parse(time.RFC3339Nano, sum.EndedAt); err == nil {
		e.endedAt = t
	}
	return e
}

// sessionKey is what a row is remembered by when the person drags it: the
// shell it is about. A row that has no session yet (a shell the hub has not
// named) is remembered by its label, since it is the only name it has.
func sessionKey(e sessionEntry) string {
	if e.session != "" {
		return e.session
	}
	return "label:" + e.label
}

// sessionDrag is the value a row carries while it is being dragged. The rows
// of one machine only take each other: dragging a row across a group would be
// a move between machines, which this is not.
type sessionDrag struct {
	machine string
	key     string
}

// orderedEntries puts a machine's rows in the order the person dragged them
// into. A row the saved order has never seen keeps the list's own place at the
// end, so a new shell joins below the one it was opened from.
func (w *window) orderedEntries(machine string, entries []sessionEntry) []sessionEntry {
	saved := w.sessionOrder[machine]
	if len(saved) == 0 {
		return entries
	}
	rank := make(map[string]int, len(saved))
	for i, key := range saved {
		if _, seen := rank[key]; !seen {
			rank[key] = i
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		ri, iok := rank[sessionKey(entries[i])]
		rj, jok := rank[sessionKey(entries[j])]
		switch {
		case iok && jok:
			return ri < rj
		case iok:
			return true
		case jok:
			return false
		default:
			return false
		}
	})
	return entries
}

// summaryOf is the last word the window has about a session, from the list its
// machine pushed.
func (w *window) summaryOf(machine, id string) (protocol.Summary, bool) {
	list := w.live
	if machine != machineLocal {
		list = w.remoteSessions[machine]
	}
	for _, s := range list {
		if s.SessionID == id {
			return s, true
		}
	}
	return protocol.Summary{}, false
}

func dismissedKey(machine, id string) string {
	if machine == machineLocal {
		return id
	}
	return machine + "\x00" + id
}

// sessionEntries is the panel's list: this window's tabs when the panel is on
// this machine, and the shells the picked machine is running when it is on
// another one.
func (w *window) sessionEntries() []sessionEntry {
	return w.entriesFor(w.selectedMachine())
}

// workspaceLeaves is the tabs the split on screen holds, in the order the body
// draws them. Nil when the body is one pane, or when a pane is still waiting for
// the hub to name its shell.
func (w *window) workspaceLeaves() []*tab {
	if w.split == nil {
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
	walk(w.split)
	for _, tb := range out {
		if tb.id == "" {
			return nil
		}
	}
	return out
}

// leavesOn is the split's panes that run on one machine.
func (w *window) leavesOn(machine string) []*tab {
	var out []*tab
	for _, tb := range w.workspaceLeaves() {
		if tb.machine == machine {
			out = append(out, tb)
		}
	}
	return out
}

// sidebarName is what a split's row calls a pane. A shell that has not named
// itself reports the machine's hostname as its title, which says nothing and
// makes four panes read as four copies of the machine: the directory it stands
// in is the better name then, and the row keeps the index for the rest.
func (w *window) sidebarName(tb *tab, machine string) string {
	name := tb.name()
	dir := shortDir(tb.cwd)
	if dir != "" && dir != name && name == w.machineName(machine) {
		return dir
	}
	return name
}

// workspaceRow is the one row a split earns in the sidebar — a session,
// its panes the bodies of the split. The sidebar lists what a person can switch
// to, not every shell behind a divider: pressing ⌘D splits the shell on screen,
// it does not quietly open a second session beside it.
func (w *window) workspaceRow(machine string, leaves []*tab) sessionEntry {
	first := leaves[0]
	entry := sessionEntry{
		machine: machine,
		session: first.id,
		label:   w.sidebarName(first, machine),
		cwd:     first.cwd,
		meta:    locales.WorkspacePanes(len(leaves)),
		holder:  first.holder(),
		pick:    func() { w.selectTab(first) },
		end: func() {
			for _, tb := range leaves {
				w.kill(tb)
			}
		},
		close: func() {
			for _, tb := range leaves {
				w.closeTab(tb)
			}
		},
	}
	for _, tb := range leaves {
		if tb.alive {
			entry.alive = true
		}
	}
	entry.status, entry.unread, entry.progress, entry.since = w.aggregateStatus(leaves)
	if sum, ok := w.summaryOf(first.machine, first.id); ok {
		entry = entry.withFacts(sum)
	}
	for _, tb := range leaves {
		if tb == w.activeTab() {
			entry.active = true
		}
	}
	if len(leaves) > 1 {
		entry.panes = make([]sessionEntry, 0, len(leaves))
		for _, tb := range leaves {
			pane := sessionEntry{
				machine: machine,
				session: tb.id,
				label:   w.sidebarName(tb, machine),
				dir:     shortDir(tb.cwd),
				cwd:     tb.cwd,
				meta:    tb.size(),
				holder:  tb.holder(),
				active:  tb == w.activeTab(),
				alive:   tb.alive,
				pick:    func() { w.selectTab(tb) },
				close:   func() { w.closeTab(tb) },
				end:     func() { w.kill(tb) },
			}
			if sum, ok := w.summaryOf(machine, tb.id); ok {
				pane = pane.withSummary(sum)
			}
			entry.panes = append(entry.panes, pane)
		}
	}
	return entry
}

// aggregateStatus is what the workspace's row says about its panes: the most
// urgent of them, with that pane's message and clock. The order is the one the
// sidebar ranks a session's panes by — needs you, then failed, then finished unseen,
// then working, then quiet.
func (w *window) aggregateStatus(leaves []*tab) (state string, unread bool, progress int, since int64) {
	weight := func(sum protocol.Summary) int {
		switch {
		case sum.Status == "waiting":
			return 50
		case sum.Status == "error":
			return 40
		case sum.Status == "idle" && sum.Unread:
			return 30
		case sum.Status == "working":
			return 20
		case sum.Status == "exited":
			return 10
		}
		return 0
	}
	best := -1
	exited := 0
	for _, tb := range leaves {
		sum, ok := w.summaryOf(tb.machine, tb.id)
		if !ok {
			continue
		}
		if sum.Status == "exited" || !sum.Alive {
			exited++
		}
		if n := weight(sum); n > best {
			best = n
			state, unread, progress, since = sum.Status, sum.Unread, sum.Progress, sum.Since
		}
	}
	if best <= 0 && exited == len(leaves) {
		return "exited", false, -1, 0
	}
	if state == "" {
		return "idle", false, -1, 0
	}
	return state, unread, progress, since
}

// entriesFor is the rows of one machine's group: this window's tabs on this
// machine, or the shells the picked machine says it is running.
func (w *window) entriesFor(machine string) []sessionEntry {
	if machine == machineLocal {
		out := make([]sessionEntry, 0, len(w.order))
		seen := map[*workspace]bool{}
		// The shells the panel has a row for, so the session roster below can
		// add the ones this window has no tab for without listing any twice.
		listed := make(map[string]bool, len(w.order))
		for _, key := range w.order {
			if tb := w.tabs[key]; tb != nil && tb.machine == machineLocal && tb.id != "" {
				listed[tb.id] = true
			}
		}
		// A split built by hand (a test, or a frame before the workspace is
		// adopted) still reads as one row: its panes are grouped even though no
		// tab carries the workspace yet.
		implicitSet := map[*tab]bool{}
		var implicit []*tab
		if w.split != nil && w.ws == nil {
			implicit = workspaceLeaves(&workspace{split: w.split})
			for _, tb := range implicit {
				implicitSet[tb] = true
			}
		}
		implicitDone := false
		for _, key := range w.order {
			tb := w.tabs[key]
			if tb == nil || tb.machine != machineLocal {
				// A shell on another machine is a row of *that* machine's panel:
				// listing it here would put a row that moves the panels to another
				// machine in the middle of this machine's shells.
				continue
			}
			if implicitSet[tb] {
				if !implicitDone {
					out = append(out, w.workspaceRow(machineLocal, implicit))
					implicitDone = true
				}
				continue
			}
			if tb.ws != nil {
				if seen[tb.ws] {
					// A pane of the workspace: the workspace's row is the one
					// place it is listed.
					continue
				}
				seen[tb.ws] = true
				if leaves := workspaceLeaves(tb.ws); len(leaves) > 1 {
					out = append(out, w.workspaceRow(machineLocal, leaves))
					continue
				}
			}
			tab := tb
			entry := sessionEntry{
				machine: machineLocal,
				session: tab.id,
				label:   tab.name(),
				cwd:     tab.cwd,
				meta:    tab.size(),
				holder:  tab.holder(),
				active:  tab == w.activeTab(),
				alive:   tab.alive,
				pick:    func() { w.selectTab(tab) },
				end:     func() { w.kill(tab) },
				close:   func() { w.closeTab(tab) },
			}
			if sum, ok := w.summaryOf(machineLocal, tab.id); ok {
				entry = entry.withSummary(sum)
			}
			out = append(out, entry)
		}
		// The session roster is the machine's, not this window's tab strip: a
		// shell whose tab was closed is still running, and a panel that hid it
		// would say this machine has two shells while every other client —
		// Windows looking at this Mac, a phone — lists all seven. The row opens
		// a tab when picked, so the roster is the same on every client and the
		// count stops depending on which machine is asking.
		for _, s := range w.live {
			if listed[s.SessionID] || (!s.Alive && !s.Recoverable) {
				continue
			}
			summary := s
			name := summary.Title
			if name == "" {
				name = filepath.Base(summary.Cwd)
			}
			if name == "" || name == "." || name == "/" {
				name = programName(summary.Shell)
			}
			if name == "" {
				name = locales.TabById(summary.SessionID)
			}
			entry := sessionEntry{
				machine: machineLocal,
				session: summary.SessionID,
				label:   name,
				meta:    fmt.Sprintf("%dx%d", summary.Cols, summary.Rows),
				holder:  summary.Controller,
				alive:   summary.Alive,
				pick:    func() { w.openOrSelect(machineLocal, summary.SessionID) },
			}
			if summary.Recoverable {
				entry.pick = func() { w.reopenSession(machineLocal, summary.SessionID) }
			} else if summary.Alive {
				entry.end = func() { w.killSessionOn(machineLocal, summary.SessionID, false) }
			}
			out = append(out, entry.withSummary(summary))
		}
		return w.orderedEntries(machine, out)
	}

	list := w.remoteSessions[machine]
	out := make([]sessionEntry, 0, len(list))
	seen := map[*workspace]bool{}
	for _, s := range list {
		if !s.Alive && w.dismissed[dismissedKey(machine, s.SessionID)] {
			continue
		}
		if tab := w.tabOf(machine, s.SessionID); tab != nil && tab.ws != nil {
			if seen[tab.ws] {
				continue
			}
			seen[tab.ws] = true
			if leaves := workspaceLeaves(tab.ws); len(leaves) > 1 {
				out = append(out, w.workspaceRow(machine, leaves))
				continue
			}
		}
		summary := s
		name := summary.Title
		if name == "" {
			name = filepath.Base(summary.Cwd)
		}
		if name == "" || name == "." || name == "/" {
			if prog := programName(summary.Shell); prog != "" {
				name = prog
			} else if strings.HasPrefix(summary.SessionID, "s") {
				name = locales.TabById(summary.SessionID[1:])
			} else if summary.SessionID != "" {
				name = locales.TabById(summary.SessionID)
			} else {
				name = locales.TabFallback()
			}
		}
		// A shell the window already has a tab for is on screen when that tab is
		// the tab on screen: picking it is switching to it, not opening a second
		// tab, which is what a tab list is for.
		tab := w.tabOf(machine, summary.SessionID)
		var close func()
		if tab != nil {
			close = func() { w.closeTab(tab) }
		}
		// Who holds it, from the freshest word the window has: a tab's lease
		// frames arrive as the lease moves, while the machine's list is a
		// broadcast that can be a push behind. A row and the pane over it naming
		// two different holders is the disagreement this row exists to avoid.
		holder := summary.Controller
		if tab != nil {
			holder = tab.holder()
		}
		entry := sessionEntry{
			machine: machine,
			session: summary.SessionID,
			label:   name,
			meta:    fmt.Sprintf("%dx%d", summary.Cols, summary.Rows),
			holder:  holder,
			active:  tab != nil && tab == w.activeTab(),
			alive:   summary.Alive,
			pick:    func() { w.openOrSelect(machine, summary.SessionID) },
			close:   close,
		}
		if summary.Recoverable {
			entry.pick = func() { w.reopenSession(machine, summary.SessionID) }
		} else if summary.Alive {
			entry.end = func() { w.killSessionOn(machine, summary.SessionID, false) }
		}
		entry = entry.withSummary(summary)
		out = append(out, entry)
	}
	// A workspace whose panes the machine's list has not caught up with still
	// gets its row: the layout is the window's own, not the broadcast's.
	for _, key := range w.order {
		tb := w.tabs[key]
		if tb == nil || tb.machine != machine || tb.ws == nil || seen[tb.ws] {
			continue
		}
		seen[tb.ws] = true
		if leaves := workspaceLeaves(tb.ws); len(leaves) > 1 {
			out = append(out, w.workspaceRow(machine, leaves))
		}
	}
	return w.orderedEntries(machine, out)
}

// sessionRow is one shell in its machine's group, drawn the way the sidebar draws
// a session: the state on the left; then the name, the directory and the branch
// it stands on, one above the other; the run time at the trailing edge; and the
// × that closes it, only while the pointer is on the row, because a row that
// wears every control it has says nothing with any of them.
//
// A row is dragged to move it in this window's order, and nothing else. While it
// is dragged the row is drawn at the place it would land, faint, under the copy
// that follows the pointer; placeRow slides it and its neighbours there.
func (w *window) sessionRow(c *ui.Context, pal *uitokens.Palette, e sessionEntry, key string, dragged bool, top float32) (dragging bool, dropFrom string) {
	hasSplit := len(e.panes) > 1
	padLeft := float32(10)
	if hasSplit {
		padLeft = 24
	}
	row := ui.Row(c).Key("row:"+e.machine+"\x00"+key).
		Height(uitokens.SessionH).FillWidth().Padding(0, 8, 0, padLeft).Gap(8).
		AlignItems(ui.Center).Radius(uitokens.RowRadius).Margin(0, 0, 1, 0).
		Label(e.label).Tooltip(w.sessionTooltip(e))
	if pal.Dark {
		// Room for the chosen row's edge in every row, so that choosing one
		// moves no text.
		row.Border(1, ui.Transparent)
	}
	firstPane := len(e.panes) == 0 || e.panes[0].active
	selected := e.active && firstPane
	if hasSplit {
		row.Draw(func(p *ui.Painter, r ui.Rect) {
			mid := r.Y + r.H/2
			trunkX := r.X + 10
			branchEnd := r.X + 19
			width := float32(1.3)
			dash := float32(1.8)
			gap := float32(2.6)
			line := pal.Text.Alpha(0.28)
			if pal.Dark {
				line = pal.Text.Alpha(0.38)
			}
			if selected {
				line = pal.Accent.Alpha(0.75)
			}
			bottomY := r.Y + r.H + 1
			// Rounded top-left corner micro-dot bracket: ╭··
			drawTreeDashV(p, trunkX, mid+3, bottomY, width, dash, gap, line)
			p.Fill(ui.Rect{X: trunkX + 0.9 - width/2, Y: mid + 0.9 - width/2, W: width, H: width}, line, width/2)
			drawTreeDashH(p, trunkX+3, branchEnd, mid, width, dash, gap, line)
		})
	}
	// The copy that follows the pointer is the framework's; this row stays where
	// it would land, as the gap the list makes room for. The drop is worked out
	// after every row of the group is drawn (see machineGroup), so no row is
	// drawn in a list that changed under it.
	row.Drag(sessionDrag{machine: e.machine, key: key})
	if row.Dragging() {
		row.Cursor(ui.CursorGrabbing)
		dragging = true
	}
	if d, ok := ui.Drop[sessionDrag](row); ok && d.machine == e.machine {
		dropFrom = d.key
	}
	// Rows sliding under the pointer during a drag would flash their hover on
	// and off as they pass; the list is being ordered, not browsed.
	hovered := row.Hovered() && !dragged && w.rowDrag == nil
	// A split's top row is its first pane's row and the tab's own: it is chosen
	// when that pane is on screen, and the panes after it are the rows under it.
	bg := ui.Transparent
	switch {
	case dragged:
		bg = pal.RowHover.Alpha(0.55)
	case selected:
		bg = pal.RowSelected
	case hovered:
		bg = pal.RowHover
	}
	row.Background(row.AnimateColor("bg", bg, ui.Animation{Duration: 110e6}))
	if selected && !dragged {
		chosen(row, pal)
	}
	if dragged {
		// The row itself is not drawn where it would land — only the slot the
		// list paints there is. What the framework paints on the pointer is a
		// copy of this element, so the fill and the lift are what make that
		// copy look picked up rather than another row passing through.
		row.Opacity(0).Background(pal.Card).
			Shadow(0, 1, 2, 0, pal.CardShadow).
			Shadow(0, 8, 22, -6, pal.FloatShadow)
	}
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(locales.TabRename()).Chosen() {
			w.beginRename(e.machine, e.session, e.label)
		}
		closeFn := e.close
		if hasSplit && len(e.panes) > 0 && e.panes[0].close != nil {
			closeFn = e.panes[0].close
		}
		if closeFn != nil && m.Item(locales.TabClose()).Chosen() {
			closeFn()
		}
		m.EditItems()
		endFn := e.end
		if hasSplit && len(e.panes) > 0 && e.panes[0].end != nil {
			endFn = e.panes[0].end
		}
		if e.alive && endFn != nil {
			if m.Item(locales.TabEndProcess()).Chosen() {
				endFn()
			}
		}
	})
	row.Children(func() {
		// The state leads the row: it is the column a person scans down when the
		// question is "which of these wants me", and at the trailing edge it was
		// read only after the name.
		status := e.status
		unread := e.unread
		progress := e.progress
		if hasSplit && len(e.panes) > 0 {
			status = e.panes[0].status
			unread = e.panes[0].unread
			progress = e.panes[0].progress
		}
		statusGlyph(c, pal, status, unread, progress, 12)
		if w.renamingIs(e.machine, e.session) {
			// The name, being edited: a field in the name's place, which Enter
			// or a press elsewhere commits and Escape lets go of.
			w.renameField(c)
			return
		}
		// What the row says under the state: what the shell is, where it stands,
		// and how long it has run. The branch is in the tooltip rather than on a
		// third line, which made every row taller than the list can spare. The
		// lease and the exit are words the tooltip keeps too; on the row, the
		// status glyph already leads with them.
		closeFn := e.close
		if hasSplit && len(e.panes) > 0 && e.panes[0].close != nil {
			closeFn = e.panes[0].close
		}
		w.rowFacts(c, pal, e, hovered, closeFn)
	})
	if w.railLand == e.machine+"\x00"+key && selected {
		// A machine picked in the rail lands on the session that needs the
		// person, not merely on the machine: the row is chosen and scrolled into
		// view once, and then the sidebar is theirs to scroll again.
		row.ScrollIntoView()
		w.railLand = ""
	}
	if row.Clicked() && !dragged {
		if hasSplit && len(e.panes) > 0 && e.panes[0].pick != nil {
			e.panes[0].pick()
		} else {
			e.pick()
		}
	}
	// A double-click on the row names the shell, the way every list on a Mac
	// renames what it lists.
	if row.DoubleClicked() {
		w.beginRename(e.machine, e.session, e.label)
	}
	w.placeRow(row, e.machine, key, top, !dragged)
	return dragging, dropFrom
}

// rowFacts draws what a session row and a split's pane row say besides their
// state: the name over the directory, and the trailing slot. The branch is not
// among them — a third line made the list taller than it can spare, so it lives
// in the tooltip instead.
func (w *window) rowFacts(c *ui.Context, pal *uitokens.Palette, e sessionEntry, hovered bool, closeFn func()) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
		name := ui.Text(c, e.label).FontSize(13.5).FixedLineHeight(18).SingleLine().Ellipsis("…")
		if e.unread {
			name.FontWeight(650)
		}
		if !e.alive {
			name.TextColor(pal.TextMuted)
		}
		// The path keeps its line even when it is empty, so a shell that has not
		// reported its directory yet lines up with every other row. The column
		// stands on the acrylic material rather than inside a card, so the line
		// takes the primary ink the card header's path already takes: on a
		// bright material the muted grey falls under 2:1 and the line cannot be
		// read at all.
		if e.failure != "" {
			ui.Text(c, e.failure).FontSize(11).FixedLineHeight(14).SingleLine().Ellipsis("…").TextColor(c.Theme().Danger)
		} else if path := rowPath(e); path != "" {
			ui.Text(c, path).FontSize(11).FixedLineHeight(14).SingleLine().Ellipsis("…").
				TextColor(pal.Text)
		} else {
			ui.Box(c).Height(14)
		}
	})
	// The trailing edge is one slot: the shell's run time at rest, the × while
	// the pointer is on the row. They take turns in the same place, so the time
	// never moves when the close arrives and the close never squeezes the time.
	// The slot is the row's own child, not a rider on the path's line: the row's
	// AlignItems then centres it where it centres the state glyph — the middle
	// of the row, where a hand goes looking for a close. Riding the path's line
	// put both the time and the × in the row's bottom half with nothing else,
	// and it is the one place the browser client's row has never put them.
	tail := ui.Row(c).Width(24).Height(20).Shrink(0).Justify(ui.End).AlignItems(ui.Center)
	tail.Children(func() {
		if e.recoverable {
			// The row is an offer, not a shell: the ↻ is always in the slot,
			// because the row's whole purpose is that it can be opened again.
			if iconButtonInk(c, iconRefresh, locales.TabReopen(), 20, pal.RowHover, pal.Text).Clicked() {
				if e.pick != nil {
					e.pick()
				}
			}
			return
		}
		if hovered && closeFn != nil {
			// The row is on the acrylic column: the × takes the row's own ink,
			// and a wash rather than an opaque square.
			if iconButtonInk(c, iconClose, locales.TabCloseNamed(e.label), 20, pal.RowHover, pal.Text).Clicked() {
				closeFn()
			}
			return
		}
		if run := runtimeText(e, c.Now()); run != "" {
			// The run time takes the row's own ink, not the muted grey: it stands
			// on the acrylic column with the path above it, where a bright
			// material leaves that grey under 2:1.
			ui.Text(c, run).FontSize(11).FixedLineHeight(14).SingleLine().
				TextColor(pal.Text).Width(24).TextAlign(ui.End)
		}
	})
	// A live shell's run time grows, and nothing else on the row changes with
	// the wall clock: one frame a little past every half minute keeps the
	// number honest without making the window redraw for it every frame.
	if !e.createdAt.IsZero() && e.endedAt.IsZero() {
		c.After(20 * time.Second)
	}
}

// drawTreeDashV draws rounded micro-dot dashes vertically along a tree trunk.
func drawTreeDashV(p *ui.Painter, x, y0, y1, width, dash, gap float32, c ui.Color) {
	if y1 <= y0 {
		return
	}
	for y := y0; y < y1; y += dash + gap {
		h := min(dash, y1-y)
		p.Fill(ui.Rect{X: x - width/2, Y: y, W: width, H: h}, c, width/2)
	}
}

// drawTreeDashH draws rounded micro-dot dashes horizontally along a tree branch.
func drawTreeDashH(p *ui.Painter, x0, x1, y, height, dash, gap float32, c ui.Color) {
	if x1 <= x0 {
		return
	}
	for x := x0; x < x1; x += dash + gap {
		w := min(dash, x1-x)
		p.Fill(ui.Rect{X: x, Y: y - height/2, W: w, H: height}, c, height/2)
	}
}

// paneRow is one terminal of a split, under the workspace's row: a delicate,
// subtle tree branch connecting from the parent down to each child pane.
func (w *window) paneRow(c *ui.Context, pal *uitokens.Palette, e sessionEntry, last bool, top float32) {
	key := sessionKey(e)
	row := ui.Row(c).Key("pane:"+e.machine+"\x00"+key).Height(uitokens.PaneH).FillWidth().
		Padding(0, 8, 0, 24).Gap(8).
		AlignItems(ui.Center).Radius(uitokens.RowRadius).Margin(0, 0, 1, 0).
		Label(e.label).Tooltip(w.sessionTooltip(e))
	if pal.Dark {
		row.Border(1, ui.Transparent)
	}
	hovered := row.Hovered() && w.rowDrag == nil
	selected := e.active
	bg := ui.Transparent
	switch {
	case selected:
		bg = pal.RowSelected
	case hovered:
		bg = pal.RowHover
	}
	row.Background(row.AnimateColor("bg", bg, ui.Animation{Duration: 110e6}))
	if selected {
		chosen(row, pal)
	}
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(locales.TabRename()).Chosen() {
			w.beginRename(e.machine, e.session, e.label)
		}
		if e.close != nil && m.Item(locales.TabClose()).Chosen() {
			e.close()
		}
		m.EditItems()
		if e.alive && e.end != nil {
			if m.Item(locales.TabEndProcess()).Chosen() {
				e.end()
			}
		}
	})
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		mid := r.Y + r.H/2
		trunkX := r.X + 10
		branchEnd := r.X + 19
		width := float32(1.3)
		dash := float32(1.8)
		gap := float32(2.6)
		line := pal.Text.Alpha(0.28)
		if pal.Dark {
			line = pal.Text.Alpha(0.38)
		}
		if selected {
			line = pal.Accent.Alpha(0.75)
		}
		topY := r.Y - 1
		if last {
			// Rounded bottom-left corner micro-dot bracket: ╰··
			drawTreeDashV(p, trunkX, topY, mid-3, width, dash, gap, line)
			p.Fill(ui.Rect{X: trunkX + 0.9 - width/2, Y: mid - 0.9 - width/2, W: width, H: width}, line, width/2)
			drawTreeDashH(p, trunkX+3, branchEnd, mid, width, dash, gap, line)
			return
		}
		// Middle T-branch micro-dot bracket: ├··
		drawTreeDashV(p, trunkX, topY, r.Y+r.H+1, width, dash, gap, line)
		drawTreeDashH(p, trunkX, branchEnd, mid, width, dash, gap, line)
	})
	row.Children(func() {
		statusGlyph(c, pal, e.status, e.unread, e.progress, 12)
		if w.renamingIs(e.machine, e.session) {
			w.renameField(c)
			return
		}
		// A pane is a session too, so it reads like one: name, directory, and
		// the run time that turns into its close on hover.
		w.rowFacts(c, pal, e, hovered, e.close)
	})
	if row.Clicked() {
		e.pick()
	}
	if row.DoubleClicked() {
		w.beginRename(e.machine, e.session, e.label)
	}
	w.placeRow(row, e.machine, "pane:"+key, top, true)
}

// sessionMeta is the row's second line: the shell's id, its size, and what it is
// to this window — 控制中, 只读 with the name of whoever holds it, 无人控制 when
// nobody does, or 已退出. It is the browser client's line, field for field, so
// the same shell reads the same in both clients.
//
// The holder is not the controller a machine reports, and the difference shows
// on another machine's panel: the hub there names this window as the controller
// of the shell it is driving from here, and a row that read that at face value
// would name this window to itself as the one to be read-only about. The tab
// knows whether the lease is this window's; the summary does not.
func (w *window) sessionMeta(e sessionEntry) string {
	parts := []string{or(e.session, locales.LabelPending())}
	if e.meta != "" {
		parts = append(parts, e.meta)
	}
	switch {
	case e.session == "":
		parts = append(parts, locales.StatePending())
	case !e.alive:
		parts = append(parts, locales.StateEnded())
	case w.holds(e):
		parts = append(parts, locales.StateControlling())
	case e.holder != "":
		parts = append(parts, locales.StateReadonly()+" "+e.holder)
	default:
		// Neither this window's nor anybody else's. 控制中 here would say a
		// person has a keyboard that nobody has, over a shell whose pane says
		// 只读 — which is what it said before there was a word for this.
		parts = append(parts, locales.StateNobody())
	}
	return strings.Join(parts, " · ")
}

// holds is whether this window is the one driving the shell a row is about. A
// row for a shell this window has no tab for is one it is not driving: the
// window gives a lease up when the shell it belongs to leaves the screen.
func (w *window) holds(e sessionEntry) bool {
	tb := w.tabOf(e.machine, e.session)
	return tb != nil && tb.held()
}

// sessionTooltip is the row's full story, the words and numbers the row itself
// has no room for: the session id, where it runs, the branch it stands on, its
// size, the state, and who holds it. The lease is here rather than on the row:
// the status glyph already leads the row with the state a person scans for.
func (w *window) sessionTooltip(e sessionEntry) string {
	lines := []string{w.machineName(e.machine), e.session}
	if e.meta != "" {
		lines = append(lines, e.meta)
	}
	if e.cwd != "" {
		lines = append(lines, e.cwd)
	} else if e.dir != "" && e.dir != e.label {
		lines = append(lines, e.dir)
	}
	if e.branch != "" {
		lines = append(lines, e.branch)
	}
	if e.failure != "" {
		lines = append(lines, e.failure)
	}
	if e.app != "" {
		lines = append(lines, "app "+e.app)
	}
	switch {
	case e.recoverable:
		lines = append(lines, locales.StateRecoverable())
	case !e.alive:
		lines = append(lines, locales.StateEnded())
	case w.holds(e):
		// This window is a client like any other, and on this machine's panel it
		// is the one holding the lease of the shell it is showing. 当前无人控制
		// here would be the window denying itself.
		lines = append(lines, locales.StateControllerSelf())
	case e.holder != "":
		lines = append(lines, locales.StateControllerOther(e.holder))
	default:
		lines = append(lines, locales.StateControllerNobody())
	}
	return strings.Join(lines, "\n")
}

// newestTabOn is the most recently opened shell this window is watching on a
// machine, or nil when it has none there.
func (w *window) newestTabOn(machine string) *tab {
	for i := len(w.order) - 1; i >= 0; i-- {
		tb := w.tabs[w.order[i]]
		if tb != nil && tb.machine == machine {
			return tb
		}
	}
	return nil
}

// selectTab puts a tab on screen, and with it the machine the panels are about:
// the 机器 and 会话 panels follow the shell a person is looking at, so switching
// to a shell on another machine moves them there rather than leaving them on
// a machine that is no longer on screen.
//
// With a split open, a tab already on screen in a pane becomes the focused
// pane, and any other tab lands in the focused pane — picking a third shell
// beside two others is asking to look at it beside them, not to lose them.
func (w *window) selectTab(tb *tab) {
	if tb == nil {
		return
	}
	// A tab in a workspace brings the whole layout back; a tab of its own puts
	// the layout away. The old fallback keeps a split built by hand (a test, or a
	// frame before the workspace was adopted) behaving as one.
	if tb.ws != nil {
		w.enterWorkspace(tb.ws, tb)
		return
	}
	if w.split != nil {
		if n := w.leafOf(tb); n != nil {
			w.focusSplit(n)
			return
		}
	}
	w.leaveWorkspace()
	w.selectTabRaw(tb)
}

// selectTabRaw is selectTab without the split: it names the tab the strip is
// about and syncs the size of a shell this window holds. The split's own paths
// call it once they have decided which pane is on screen.
func (w *window) selectTabRaw(tb *tab) {
	for i, key := range w.order {
		if w.tabs[key] != tb {
			continue
		}
		w.selected = i
		if tb.machine != "" {
			w.machineSel = tb.machine
		}
		if tb.held() {
			tb.conn.syncSize(0, 0)
		}
		w.noteLayout()
		w.invalidate()
		return
	}
}

// openOrSelect shows the tab watching a shell, or opens one. Clicking a shell
// that is already open has to switch to it: a list that only reacts the first
// time a shell is picked is not a list of tabs.
func (w *window) openOrSelect(machine, sessionID string) {
	if tb := w.tabOf(machine, sessionID); tb != nil {
		// A tab whose link went away renders nothing new, ever — selecting it
		// would put a dead pane on screen and explain nothing. Give it the
		// machine's link as it now stands first, so the click lands on a pane
		// that can show the shell again.
		if tb.sess != nil && tb.sess.link.dead() {
			if l := w.linkTo(machine); l != nil {
				w.watchTab(tb, l, machine, sessionID)
			}
		}
		w.selectTab(tb)
		return
	}
	if machine == machineLocal {
		// A shell of this machine's can be listed before it has a tab: its tab was
		// closed while the shell kept running. Picking the row opens one again,
		// which is what makes the local roster read like the remote one.
		for _, s := range w.live {
			if s.SessionID != sessionID || !s.Alive {
				continue
			}
			if err := w.mount(s); err != nil {
				w.setNotice(err.Error())
				return
			}
			if tb := w.tabOf(machineLocal, sessionID); tb != nil {
				w.selectTab(tb)
			}
			return
		}
		return
	}
	// A session row outlives its machine: the list the panel draws is the last
	// one the machine pushed, and it stays on screen while the machine is gone.
	// Opening a tab for one cannot paint anything — there is no stream to attach
	// over — and the white pane that follows reads as a broken app rather than as
	// a machine that is simply not there. The roster is the authority on
	// presence, so it answers this before a tab exists to be blank.
	if !w.machineOnline(machine) {
		w.linkNote = locales.AppMachineOffline(w.machineName(machine))
		w.setNotice(w.linkNote)
		w.invalidate()
		diag.Infof("term", "session not opened: machine offline machine=%s session=%s", machine, sessionID)
		return
	}
	if tb := w.openTab(machine, sessionID); tb != nil {
		w.showInFocus(tb)
	} else {
		w.linkNote = w.noLinkReason(machine)
	}
}

// stepTab moves the shell on screen to the next or previous tab this window has
// open, whichever machine each one runs on — what a tab strip's own keys do, and
// the reason the panel's rows are not the only way between shells.
func (w *window) stepTab(delta int) {
	if len(w.order) < 2 {
		return
	}
	on := w.activeTab()
	at := 0
	for i, key := range w.order {
		if w.tabs[key] == on {
			at = i
			break
		}
	}
	next := (at + delta) % len(w.order)
	if next < 0 {
		next += len(w.order)
	}
	if tb := w.tabs[w.order[next]]; tb != nil {
		w.selectTab(tb)
	}
}

// railDigits are the keys ⌘1…⌘9 answer to, in the order the numbers run. They
// name a machine in the rail, not a tab: machines are what a person switches
// between now, and the strip's order is the order the keys follow.
var railDigits = []ui.Key{
	ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5,
	ui.Key6, ui.Key7, ui.Key8, ui.Key9,
}

// ownMachine reports whether a roster entry is this machine. A roster is keyed
// by the device id a machine was enrolled under, while the window knows itself
// by hostname, so both are checked: without the device one, a fleet panel lists
// the machine you are sitting at as another machine — and offers to open its own
// shells over the relay.
func (w *window) ownMachine(m tunnel.Machine) bool {
	if m.ID == machineLocal {
		return true
	}
	if w.fleet == nil {
		return false
	}
	if m.ID == w.fleet.Host().Hostname {
		return true
	}
	_, device := w.fleet.RelayIdentity()
	return device != "" && m.ID == device
}

// localEntry is this machine as the panel lists it: the same shape as a roster
// entry, so one row draws both and nothing about the first row is special.
func (w *window) localEntry() tunnel.Machine {
	name, _ := w.localMachine()
	entry := tunnel.Machine{ID: machineLocal, Name: name, Online: true}
	if w.fleet != nil {
		entry.Host = w.fleet.Host()
	}
	return entry
}

// machineChoice is one machine in the panel. Picking a machine is what this
// panel is for, so the row a person is driving is the row that looks picked: a
// left bar in the accent, a raised ground, and the hover a plain row has.

// machineByID is a roster entry, or this machine's when asked for it.
func (w *window) machineByID(id string) (tunnel.Machine, bool) {
	if id == machineLocal {
		return w.localEntry(), true
	}
	for _, m := range w.roster {
		if m.ID == id {
			return m, true
		}
	}
	if w.fleet != nil {
		if c := w.fleet.RelayClient(); c != nil {
			if m, ok := c.Machine(id); ok {
				return m, true
			}
		}
	}
	return tunnel.Machine{}, false
}

// machineName is what the panels call a machine: its own name without the
// mDNS suffix a local network adds, or the id when the roster has never heard
// of it.
func (w *window) machineName(id string) string {
	if m, ok := w.machineByID(id); ok && m.Name != "" {
		return machineDisplayHost(m.Name, id)
	}
	if id == machineLocal {
		return locales.MachineLocal()
	}
	return machineDisplayHost(id, id)
}

// lookAtMachine opens the window's link to a machine and asks what it runs. A
// second look re-uses the stream, so the panel can be looked at freely. It is
// what picking a machine does; a machine the window cannot reach says why, in
// the panel, because a click that does nothing is the one thing a fleet panel
// must never do.
func (w *window) lookAtMachine(machine string) {
	w.ensureSessionList(machine)
}

// leaseColor is a shell's dot: the same three states the row's words and badge
// name, in one colour each. Green is the ordinary case — this window drives the
// shell, or nobody is named and the machine in front of the PTY has it. Grey is
// a shell another client is typing into: a state, not a fault, and the one the
// pane's 只读 chip and the composer's placeholder already say in words. Red is a
// shell that is gone.
//
// Amber is deliberately not among them. It is the read-only colour on the chip
// and the badge, and a dot that also carried it would be the second place saying
// the same thing in a different vocabulary.
func (w *window) leaseColor(t *ui.Theme, machine, sessionID, controller string, alive bool) ui.Color {
	if !alive {
		return t.Danger
	}
	if tb := w.tabOf(machine, sessionID); tb != nil && tb.held() {
		return t.Success
	}
	if controller != "" {
		return shellColorsFor(t).quiet
	}
	return t.Success
}

// localMachine is this machine's row: its name, and the line under it. A window
// with no fleet behind it — a test's, or one whose fleet is gone — still says
// what it is rather than drawing an empty row.
func (w *window) localMachine() (name, meta string) {
	host := w.hostName()
	if host == "" {
		host = locales.MachineLocal()
	}
	if w.fleet == nil {
		return host, locales.MachinePlatformUnknown()
	}
	h := w.fleet.Host()
	return host, h.Platform + "/" + h.Arch + " · " + locales.MachineSessionsCount(w.localSessionCount())
}

// localSessionCount is the number the machine row shows. It is the live session
// roster, not the tab strip: the panel under it lists every running shell, and a
// count of open tabs above a list of seven sessions is the disagreement this
// window used to have with every other client.
func (w *window) localSessionCount() int {
	seen := make(map[string]bool, len(w.live))
	n := 0
	for _, s := range w.live {
		if s.Alive {
			n++
			seen[s.SessionID] = true
		}
	}
	// A tab created a moment ago is alive before the next roster broadcast
	// names it; counting only the roster would make the number dip for a frame.
	for _, key := range w.order {
		tb := w.tabs[key]
		if tb == nil || tb.machine != machineLocal || tb.id == "" || !tb.alive || seen[tb.id] {
			continue
		}
		n++
		seen[tb.id] = true
	}
	if n == 0 {
		// A window whose only tab is still waiting for its session id has no
		// roster entry to count, but it does have one shell to show.
		return len(w.order)
	}
	return n
}

// hostName is what this machine calls itself.
func (w *window) hostName() string {
	if w.fleet == nil {
		return ""
	}
	return w.fleet.Host().Hostname
}

// relayOn reports whether this machine is enrolled with a relay. A window with
// no fleet has no relay, which is the same answer as one with the link off.
func (w *window) relayOn() bool {
	return w.fleet != nil && w.fleet.RelayOn()
}

// machineNote is the line under the machines: what the panel is for, and what is
// stopping it from being more than this machine. It is the honest answer to
// "where are my other machines?".
func (w *window) machineNote() string {
	if !w.relayOn() {
		return locales.MachineNoteLocalOnly()
	}
	if w.fleet.RelayClient() == nil {
		return locales.MachineNoteNoToken()
	}
	return locales.MachineNoteReady()
}

// machineCount is what the panel's title counts: this machine, and every other
// machine the roster says is online. The relay row is not a machine — it is what
// makes the fleet — so it never counts.
func (w *window) machineCount() int {
	n := 1
	for _, m := range w.roster {
		if m.Online && !w.ownMachine(m) {
			n++
		}
	}
	return n
}

// relayColor is the relay row's dot: green once the relay has welcomed this
// member, amber while the link is being established, and quiet when it is down
// — the same three answers the strip's service dot gives.

// panelHead is a panel's title row: the name, a count of what it holds, and
// whatever controls the panel needs on the right. The name is a small quiet
// capital — the browser client's .side-title — so the panels read as headings
// over the rows rather than as rows themselves.
