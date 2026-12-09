package session

// The manifest: the shells this machine had when it last wrote them down.
//
// A daemon restart takes every PTY with it. The descriptor is the process's
// own, and a descriptor does not outlive its owner; nothing in this package can
// change that. What can outlive it is the shape — which shells there were,
// where each stood, what it was called, how big its rectangle was — and that is
// what this file keeps. A client that reconnects after a restart is then shown
// the rows it left behind, each offering to open a shell in the same place,
// instead of being shown nothing at all and left to remember.
//
// It is a file of its own rather than part of the settings, because the two are
// different kinds of fact: the settings are a person's choices, and these are
// what the machine was doing.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	// maxRecords bounds one file. A machine that has opened a thousand shells
	// over a month must not hand a thousand rows to a client that reconnects;
	// the oldest go first, because a shell nobody has touched in days is not the
	// one being looked for.
	maxRecords = 50
	// recordKeep drops a record nobody has seen for a week, for the same reason:
	// the list is a memory of what was running, not an archive of everything.
	recordKeep = 7 * 24 * time.Hour
	// flushQuiet is the shortest time between two writes. Records are refreshed
	// whenever a list is built — a shell's directory changes, a program renames
	// its terminal — and a file written on each of those would turn a `cd` into
	// a disk write. A restart loses at most this much of where a shell stood.
	flushQuiet = 5 * time.Second
)

// Record is one shell as it stood: enough to draw its row again and to open a
// shell in the same place. It carries nothing about the process, because the
// process did not survive, and nothing about its output, which is the ring's
// business.
type Record struct {
	ID        string    `json:"id"`
	Cwd       string    `json:"cwd,omitempty"`
	Shell     string    `json:"shell,omitempty"`
	Title     string    `json:"title,omitempty"`
	Cols      int       `json:"cols,omitempty"`
	Rows      int       `json:"rows,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	// SeenAt is when the record was last refreshed, which is what ages it out.
	SeenAt time.Time `json:"seenAt"`
}

// manifestFile is the file's own shape, versioned so a later change can read an
// older file rather than guess at it.
type manifestFile struct {
	Version int      `json:"version"`
	Records []Record `json:"records"`
}

const manifestVersion = 1

// Manifest is the shells written down for the next start, and the file they
// live in. The zero value is unusable: OpenManifest makes one.
type Manifest struct {
	path string

	mu      sync.Mutex
	records map[string]Record
	dirty   bool
	written time.Time
}

// OpenManifest reads the manifest at path. A file that is not there is a
// machine that has never run: an empty manifest, not an error. A file that is
// there but unreadable is reported, and the caller decides — the daemon starts
// without it rather than refusing to run because a file it could have written
// itself has been edited by hand or truncated by a crash.
func OpenManifest(path string) (*Manifest, error) {
	mf := &Manifest{path: path, records: map[string]Record{}}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return mf, nil
	case err != nil:
		return mf, err
	}
	var f manifestFile
	if err := json.Unmarshal(data, &f); err != nil {
		return mf, fmt.Errorf("manifest %s: %w", path, err)
	}
	for _, r := range f.Records {
		if r.ID == "" {
			continue
		}
		mf.records[r.ID] = r
	}
	mf.pruneLocked(time.Now())
	return mf, nil
}

// Path is where the manifest lives.
func (mf *Manifest) Path() string { return mf.path }

// Record writes down one shell's shape, replacing what was there for its id. A
// shell that is reopened under the id it had keeps one record, not two: the id
// is what a client's tab and a saved layout name.
func (mf *Manifest) Record(r Record) {
	if mf == nil || r.ID == "" {
		return
	}
	mf.mu.Lock()
	defer mf.mu.Unlock()
	if r.SeenAt.IsZero() {
		r.SeenAt = time.Now()
	}
	mf.records[r.ID] = r
	// Aged against the clock, not against the record's own last sighting: a
	// record that arrives already old is old.
	mf.pruneLocked(time.Now())
	mf.dirty = true
}

// Forget drops a shell's record. It is what a close means — a person ended that
// shell — and what a shell that exited on its own means: the user watched it
// end, so it is not waiting to be restored.
func (mf *Manifest) Forget(id string) {
	if mf == nil || id == "" {
		return
	}
	mf.mu.Lock()
	defer mf.mu.Unlock()
	if _, ok := mf.records[id]; !ok {
		return
	}
	delete(mf.records, id)
	mf.dirty = true
}

// List returns the records oldest first, so a client that shows them in order
// shows them in the order the shells were opened.
func (mf *Manifest) List() []Record {
	if mf == nil {
		return nil
	}
	mf.mu.Lock()
	defer mf.mu.Unlock()
	out := make([]Record, 0, len(mf.records))
	for _, r := range mf.records {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Len is how many shells are written down.
func (mf *Manifest) Len() int {
	if mf == nil {
		return 0
	}
	mf.mu.Lock()
	defer mf.mu.Unlock()
	return len(mf.records)
}

// Flush writes the file if anything has changed and the last write is old
// enough. It is the one callers need: a list is built several times a second on
// a busy machine, and this makes the cost of that a map write rather than a
// disk write.
func (mf *Manifest) Flush() error {
	if mf == nil {
		return nil
	}
	mf.mu.Lock()
	if !mf.dirty || time.Since(mf.written) < flushQuiet {
		mf.mu.Unlock()
		return nil
	}
	mf.mu.Unlock()
	return mf.Save()
}

// Save writes the file now, if anything has changed. A daemon that is stopping
// saves unconditionally through this, because the write it is about to skip is
// the one the next start depends on.
func (mf *Manifest) Save() error {
	if mf == nil {
		return nil
	}
	mf.mu.Lock()
	if !mf.dirty {
		mf.mu.Unlock()
		return nil
	}
	records := make([]Record, 0, len(mf.records))
	for _, r := range mf.records {
		records = append(records, r)
	}
	sort.Slice(records, func(i, j int) bool {
		if !records[i].CreatedAt.Equal(records[j].CreatedAt) {
			return records[i].CreatedAt.Before(records[j].CreatedAt)
		}
		return records[i].ID < records[j].ID
	})
	path := mf.path
	mf.mu.Unlock()

	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("manifest: %w", err)
		}
	}
	data, err := json.MarshalIndent(manifestFile{Version: manifestVersion, Records: records}, "", "  ")
	if err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	data = append(data, '\n')
	// Write through a temporary file in the same directory and rename it: a
	// crash mid-write leaves the previous manifest whole rather than a truncated
	// file that says this machine had no shells.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".sessions-*.json")
	if err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("manifest: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("manifest: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	mf.mu.Lock()
	mf.dirty = false
	mf.written = time.Now()
	mf.mu.Unlock()
	return nil
}

// pruneLocked drops records past their keep and, if that was not enough, the
// oldest ones past the cap.
func (mf *Manifest) pruneLocked(now time.Time) {
	for id, r := range mf.records {
		if now.Sub(r.SeenAt) > recordKeep {
			delete(mf.records, id)
			mf.dirty = true
		}
	}
	if len(mf.records) <= maxRecords {
		return
	}
	ids := make([]string, 0, len(mf.records))
	for id := range mf.records {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := mf.records[ids[i]], mf.records[ids[j]]
		if !a.SeenAt.Equal(b.SeenAt) {
			return a.SeenAt.Before(b.SeenAt)
		}
		return ids[i] < ids[j]
	})
	for _, id := range ids[:len(ids)-maxRecords] {
		delete(mf.records, id)
		mf.dirty = true
	}
}
