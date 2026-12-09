// Package settings stores the desktop shell's preferences on disk.
//
// Everything the settings window changes lives here: the terminal's font, the
// relay this machine joins, and whether the local service that serves browsers
// is on. A Store is safe for concurrent use, because the window's UI thread and
// the goroutines that carry out a change do not run on the same schedule.
package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// DefaultFontSize is the terminal size the settings window offers on a first
// run, in DIPs. It matches the terminal plugin's own default (13), so the
// number the window shows is the one the terminal is actually using.
const DefaultFontSize = 13

// The acrylic material's bounds and first-run values.
const (
	// MinOpacity is the most transparent a work card can be.
	MinOpacity = 0.30
	// DefaultOpacity is what a first run gets: the most transparent card, so
	// the acrylic material reads as the window's own surface.
	DefaultOpacity = MinOpacity
	// DefaultBlur is what a first run gets: the acrylic material, the ground the
	// sidebar and the cards are designed against.
	DefaultBlur = "deep"
)

// Settings are the desktop shell's persisted preferences. The zero value is
// what a first run gets: the system font at the plugin's own default size, no
// relay, and the local service on.
type Settings struct {
	// FontFamily is the terminal's font family list. Empty means the system's
	// monospaced font.
	FontFamily string `json:"fontFamily,omitempty"`
	// FontSize is the terminal's size in DIPs. Zero keeps the plugin's default,
	// which is DefaultFontSize.
	FontSize float64 `json:"fontSize,omitempty"`

	// ViewerFitOff stops a shell this window only watches from shrinking its
	// text until the whole of the remote screen fits the pane. False — what a
	// first run and a missing key both give — fits it, because a watched screen
	// that is wider than the pane otherwise shows only its left edge. The
	// shell's own size never changes either way: the PTY belongs to whoever
	// holds the lease.
	ViewerFitOff bool `json:"viewerFitOff,omitempty"`

	// RelayURL is the relay's member endpoint, such as
	// wss://relay.example/relay/agent. Empty disables the link.
	RelayURL string `json:"relayUrl,omitempty"`
	// DeviceID and DeviceSecret are this machine's relay credential.
	DeviceID     string `json:"deviceId,omitempty"`
	DeviceSecret string `json:"deviceSecret,omitempty"`
	// RelayCA is a PEM file holding the certificate that signed the relay's
	// TLS certificate. It is how a desktop shell trusts a relay behind a
	// private CA or a self-signed certificate, without installing it
	// system-wide. Empty means "use the system roots".
	RelayCA string `json:"relayCA,omitempty"`
	// RelayOn asks the shell to keep a link to RelayURL while it runs.
	RelayOn bool `json:"relayOn,omitempty"`

	// ServerOff turns off the local HTTP service that serves the browser
	// client. False — the value a first run and a missing key both give — keeps
	// it on, which is what a desktop shell normally wants.
	ServerOff bool `json:"serverOff,omitempty"`

	// ControlOff refuses other clients — a browser, a phone, another machine —
	// the control of this machine's shells: they may watch, and that is all.
	// False keeps the normal answer, which is that joining a relay is the consent
	// to be driven from elsewhere. The machine's own window is never refused,
	// because a switch on a machine must not lock the machine out of itself.
	ControlOff bool `json:"controlOff,omitempty"`

	// Theme is the desktop shell's appearance: "light" or "dark". Empty — what a
	// first run gets — follows the system.
	Theme string `json:"theme,omitempty"`

	// BackgroundOpacity is the terminal card and window opacity, between
	// MinOpacity and 1.0. Zero keeps DefaultOpacity.
	BackgroundOpacity float64 `json:"backgroundOpacity,omitempty"`

	// BackgroundBlur is the blur intensity of the frosted material: "none", "subtle",
	// "medium" or "deep". Empty follows DefaultBlur (the acrylic material).
	BackgroundBlur string `json:"backgroundBlur,omitempty"`

	// The four notifications below are on unless they are turned off, so each
	// field names what turns it off rather than what turns it on: a first run,
	// and a settings file that predates the field, notifies.
	//
	// NotifyWaitingOff stops the notification a session sends when it comes to
	// need the user, NotifyDoneOff the one an agent sends when it finishes, and
	// NotifyErrorOff the one a program sends when it reports a failure.
	NotifyWaitingOff bool `json:"notifyWaitingOff,omitempty"`
	NotifyDoneOff    bool `json:"notifyDoneOff,omitempty"`
	NotifyErrorOff   bool `json:"notifyErrorOff,omitempty"`
	// DockBadgeOff hides how many sessions need the user from the Dock icon.
	DockBadgeOff bool `json:"dockBadgeOff,omitempty"`

	// Keybinds are the shortcuts the user changed, by the action id the window
	// names them with: "session.new": "cmd+t". An accelerator the file holds
	// wins over the action's default, and an empty one unbinds it — which is why
	// the map's keys are consulted, not only its values.
	Keybinds map[string]string `json:"keybinds,omitempty"`

	// Language is the interface language, as a BCP 47 tag of the languages the
	// app is written in: "zh-Hans" or "en". Empty — what a first run gets —
	// follows the languages the system says the person reads.
	Language string `json:"language,omitempty"`

	// SessionOrder is the order the person dragged each machine's session rows
	// into, by machine id and then session id. The hub lists sessions oldest
	// first for every client; this is the one window's own arrangement, so it
	// is kept here rather than pushed to the fleet.
	SessionOrder map[string][]string `json:"sessionOrder,omitempty"`

	// HiddenMachines are the machines the person folded out of the sidebar, by
	// machine id. A missing key, and a first run, show every machine. It is a
	// preference rather than the window's state: a hidden machine that comes to
	// need the user still appears, because quiet must not become silent.
	HiddenMachines []string `json:"hiddenMachines,omitempty"`

	// MachineIcons are the glyphs the person picked for machines, by machine id
	// and by the key in the machine icon menu ("laptop", "server", …). A
	// machine with no entry follows the name rule, so a fleet nobody has touched
	// still gets glyphs that suggest what its machines are.
	MachineIcons map[string]string `json:"machineIcons,omitempty"`

	// AutoReopen opens the shells the saved layout names when the next run
	// starts, instead of offering them as rows. Off — what a first run and a
	// missing key both give — restores only the shape: the rows come back, and
	// each one opens a shell where it stood when the person picks it.
	AutoReopen bool `json:"autoReopen,omitempty"`

	// Layout is this window's arrangement of shells: the strip's order, the tab
	// that was on screen, and the split trees that grouped some of them. It is
	// kept here for the same reason SessionOrder is — it describes one window's
	// view of shells the hub owns, not the fleet's state — and every tab in it
	// is named by the session id a restart keeps, so reopening a shell puts it
	// back in the place the layout names.
	Layout *Layout `json:"layout,omitempty"`
}

// Layout is the desktop window's arrangement as the last run left it. Tabs is
// the strip's order, including the panes of a split; a tab that shared a split
// also appears as a leaf in one of Trees. A session the machine no longer runs
// is not opened by the layout — its row is offered instead — and the tree waits
// until every pane it names has come back.
type Layout struct {
	Tabs   []LayoutTab  `json:"tabs,omitempty"`
	Active *LayoutTab   `json:"active,omitempty"`
	Trees  []LayoutTree `json:"trees,omitempty"`
}

// LayoutTab names one tab: a session on a machine. An empty Machine is the
// machine the window runs on, which is the common case and the one that keeps
// the file readable.
type LayoutTab struct {
	Machine string `json:"machine,omitempty"`
	Session string `json:"session"`
}

// LayoutTree is one split: the shape of the panes, the pane that had the
// keyboard, and whether that pane was zoomed.
type LayoutTree struct {
	Split  *LayoutSplit `json:"split,omitempty"`
	Focus  string       `json:"focus,omitempty"`
	Zoomed bool         `json:"zoomed,omitempty"`
}

// LayoutSplit is one node of a split tree: a leaf when Session is set, and a
// branch of two otherwise. Side is true for panes beside each other and false
// for one above the other; Pct is the share the first child takes.
type LayoutSplit struct {
	Machine string       `json:"machine,omitempty"`
	Session string       `json:"session,omitempty"`
	Side    bool         `json:"side,omitempty"`
	Pct     float32      `json:"pct,omitempty"`
	A       *LayoutSplit `json:"a,omitempty"`
	B       *LayoutSplit `json:"b,omitempty"`
}

// Opacity returns the background opacity between MinOpacity and 1.0, or
// DefaultOpacity when the file has no value.
func (s Settings) Opacity() float64 {
	if s.BackgroundOpacity > 0 {
		return min(max(s.BackgroundOpacity, MinOpacity), 1.0)
	}
	return DefaultOpacity
}

// Blur returns the blur intensity ("none", "subtle", "medium", "deep"), or
// DefaultBlur when the file has no value or a bad one.
func (s Settings) Blur() string {
	switch s.BackgroundBlur {
	case "none", "subtle", "medium", "deep":
		return s.BackgroundBlur
	}
	return DefaultBlur
}

// DirOverridden reports whether Dir was pointed somewhere by the environment —
// a test's directory, or a portable copy's own home. Such a copy is a Beacon of
// its own: its settings, its relay enrollment and its shells are separate, so
// it runs beside the installed app rather than as another launch of it.
func DirOverridden() bool {
	return os.Getenv("BEACON_CONFIG_HOME") != "" || os.Getenv("TERM_FLEET_CONFIG_HOME") != ""
}

// Dir is where the desktop shell keeps its settings. BEACON_CONFIG_HOME or
// TERM_FLEET_CONFIG_HOME overrides it, which is how tests and a portable copy keep their own file.
func Dir() string {
	if d := os.Getenv("BEACON_CONFIG_HOME"); d != "" {
		return d
	}
	if d := os.Getenv("TERM_FLEET_CONFIG_HOME"); d != "" {
		return d
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	beaconDir := filepath.Join(base, "beacon")
	if _, err := os.Stat(beaconDir); err == nil {
		return beaconDir
	}
	legacyDir := filepath.Join(base, "term-fleet")
	if _, err := os.Stat(legacyDir); err == nil {
		return legacyDir
	}
	return beaconDir
}

// Path is the settings file inside dir.
func Path(dir string) string { return filepath.Join(dir, "settings.json") }

// Load reads the settings in dir. A missing or damaged file is not an error:
// both yield the zero Settings, so a half-written file can never keep the shell
// from starting.
func Load(dir string) Settings {
	b, err := os.ReadFile(Path(dir))
	if err != nil {
		return Settings{}
	}
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{}
	}
	return s
}

// Save writes the settings to dir, replacing the file atomically so a crash
// mid-write leaves the previous settings intact rather than a truncated file.
func Save(dir string, s Settings) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')

	tmp, err := os.CreateTemp(dir, "settings-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name) // no-op once the rename below has succeeded

	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0o600); err != nil {
		return err
	}
	return os.Rename(name, Path(dir))
}

// Store is Settings kept in one file, safe for concurrent use.
type Store struct {
	mu  sync.Mutex
	dir string
	cur Settings
}

// Open loads the settings in dir into a store. It never fails; a first run
// starts from the zero Settings.
func Open(dir string) *Store {
	return &Store{dir: dir, cur: Load(dir)}
}

// Dir is the directory the store writes to.
func (s *Store) Dir() string { return s.dir }

// Get returns a copy of the current settings.
func (s *Store) Get() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur
}

// Update applies fn to the current settings and writes the result. It returns
// the settings as stored, so the caller can apply exactly what was persisted —
// and the old ones, on the rare write that fails.
func (s *Store) Update(fn func(*Settings)) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cur
	fn(&next)
	if err := Save(s.dir, next); err != nil {
		return s.cur, err
	}
	s.cur = next
	return next, nil
}
