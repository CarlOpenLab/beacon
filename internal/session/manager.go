package session

import (
	"sort"
	"sync"
	"time"

	"github.com/CarlOpenLab/beacon/internal/protocol"
)

// Manager is the set of live sessions on this machine, and the memory of the
// ones a restart took.
type Manager struct {
	mu       sync.Mutex
	sessions map[string]*Session
	// manifest is where the shells are written down for the next start. It is
	// nil when nothing is written down, which is what a test or an embedded hub
	// gets: persistence is something a binary asks for, not something the package
	// does behind its back.
	manifest *Manifest
	// stopping is set once Shutdown begins. From then on a shell that ends is
	// ending because the daemon is ending, not because a person closed it, and
	// its record is exactly what the next start needs.
	stopping bool
}

func NewManager() *Manager {
	return &Manager{sessions: map[string]*Session{}}
}

// Persist writes the shells down in mf, so a start after a restart can offer
// them back. It is called once, before any session exists.
func (m *Manager) Persist(mf *Manifest) {
	m.mu.Lock()
	m.manifest = mf
	m.mu.Unlock()
}

// Manifest is where the shells are written down, or nil.
func (m *Manager) Manifest() *Manifest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.manifest
}

// Create starts a session under id, or hands back the live one already using
// that id so a reconnecting client does not spawn a second shell.
//
// An id that names a recorded shell rather than a live one is how a recoverable
// row is reopened: the shell comes back under the id it had, so the tab, the
// split and the layout that named it go on naming it.
func (m *Manager) Create(id string, cols, rows int, cwd, shell string) (s *Session, reused bool, err error) {
	m.mu.Lock()
	if existing, ok := m.sessions[id]; ok && existing.Alive() {
		m.mu.Unlock()
		return existing, true, nil
	}
	started, err := Start(id, cols, rows, cwd, shell)
	if err != nil {
		m.mu.Unlock()
		return nil, false, err
	}
	m.sessions[id] = started
	m.mu.Unlock()
	m.writeDown(started.Summary())
	return started, false, nil
}

func (m *Manager) Get(id string) (*Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	return s, ok
}

// List returns live sessions in a stable order: oldest first, ties broken by
// id. Clients render exactly this order, which is what keeps the phone list
// and the PC list one-to-one across reconnects.
func (m *Manager) List() []*Session {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Restored lists the shells this machine had, except the ones a live session
// has taken back. Oldest first, like List, so a client can put them after the
// live rows without reordering anything.
func (m *Manager) Restored() []Record {
	m.mu.Lock()
	manifest := m.manifest
	live := make(map[string]bool, len(m.sessions))
	for id := range m.sessions {
		live[id] = true
	}
	m.mu.Unlock()
	if manifest == nil {
		return nil
	}
	records := manifest.List()
	out := records[:0]
	for _, r := range records {
		if !live[r.ID] {
			out = append(out, r)
		}
	}
	return out
}

// Touch writes down where these live shells stand now. It is called while a
// session list is built, which on a busy machine is several times a second, so
// the record is a map write and the file is only written once the last write is
// old enough.
func (m *Manager) Touch(sums []protocol.Summary) {
	m.mu.Lock()
	manifest := m.manifest
	m.mu.Unlock()
	if manifest == nil {
		return
	}
	now := time.Now()
	for _, sum := range sums {
		if sum.SessionID == "" || !sum.Alive {
			// A recoverable row is a record already; touching it would keep a
			// shell nobody has opened in a week alive forever, because every list
			// would refresh it.
			continue
		}
		created, err := time.Parse(time.RFC3339Nano, sum.CreatedAt)
		if err != nil {
			created = now
		}
		manifest.Record(Record{
			ID:        sum.SessionID,
			Cwd:       sum.Cwd,
			Shell:     sum.Shell,
			Title:     sum.Title,
			Cols:      sum.Cols,
			Rows:      sum.Rows,
			CreatedAt: created,
			SeenAt:    now,
		})
	}
	_ = manifest.Flush()
}

// writeDown records one shell the moment it starts, so a daemon that is killed
// before it ever builds a list still says the shell existed.
func (m *Manager) writeDown(sum protocol.Summary) {
	m.Touch([]protocol.Summary{sum})
}

// Forget drops a session after its process has exited. Its record goes with it:
// the user watched that shell end, so it is not waiting to be restored — unless
// the daemon itself is stopping, in which case the records are the whole point.
func (m *Manager) Forget(id string) {
	m.mu.Lock()
	delete(m.sessions, id)
	manifest, stopping := m.manifest, m.stopping
	m.mu.Unlock()
	if manifest == nil || stopping {
		return
	}
	manifest.Forget(id)
	_ = manifest.Flush()
}

// Close ends a session because a client asked: a tab closed, a shell killed.
// The record goes too, because the next start must not offer back a shell
// somebody deliberately ended.
func (m *Manager) Close(id string) error {
	s, ok := m.Get(id)
	if !ok {
		return ErrClosed
	}
	err := s.Close()
	if err == nil {
		if manifest := m.Manifest(); manifest != nil {
			manifest.Forget(id)
			_ = manifest.Flush()
		}
	}
	return err
}

// Shutdown ends every session, children included, and writes the manifest one
// last time. The shells die here; the record of them is what the next start
// reads, so it is saved rather than aged out.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	m.stopping = true
	manifest := m.manifest
	m.mu.Unlock()
	for _, s := range m.List() {
		_ = s.Close()
	}
	if manifest != nil {
		_ = manifest.Save()
	}
}
