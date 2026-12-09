package session

import "sync"

// Ring keeps the recent output of one PTY in a byte-offset address space.
//
// Offsets are absolute and monotonic: they never reset, so a client that
// reconnects can say "give me everything after N" and receive only the gap
// instead of a replay. Once the buffer exceeds its limit the oldest bytes are
// dropped from the front and ReadFrom reports that as truncated.
//
// The bytes live in a circle: a write that overflows moves the oldest byte's
// index rather than sliding the whole buffer down. A session that has printed
// more than its limit — every long-lived one — would otherwise copy its entire
// history for each chunk a program writes, which is what a build log's flood
// of output used to cost: 1 MiB moved per 32 KiB read.
type Ring struct {
	mu    sync.Mutex
	buf   []byte // grows to limit and never past it; len(buf) is its capacity in use
	head  int    // index in buf of the oldest byte
	size  int    // bytes held: always total-start
	start int64  // absolute offset of the oldest byte
	total int64  // absolute offset one past the newest byte
	limit int
}

func NewRing(limit int) *Ring {
	if limit <= 0 {
		limit = 4096
	}
	return &Ring{limit: limit}
}

// Write appends p, evicting the oldest bytes if the buffer overflows.
func (r *Ring) Write(p []byte) {
	if len(p) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	r.total += int64(len(p))
	if len(p) >= r.limit {
		// The write alone is longer than everything the ring can hold: only its
		// last limit bytes survive, and nothing that was there before them.
		if len(r.buf) < r.limit {
			r.buf = make([]byte, r.limit)
		}
		copy(r.buf, p[len(p)-r.limit:])
		r.head, r.size = 0, r.limit
		r.start = r.total - int64(r.limit)
		return
	}

	// Grow towards the limit, linearising what is held. This happens only
	// while the ring is still filling, so the copy is paid once per doubling.
	if need := r.size + len(p); need > len(r.buf) && len(r.buf) < r.limit {
		grown := min(max(need, 2*len(r.buf)), r.limit)
		nb := make([]byte, grown)
		n := copy(nb, r.buf[r.head:min(r.head+r.size, len(r.buf))])
		if n < r.size {
			copy(nb[n:], r.buf[:r.size-n])
		}
		r.buf, r.head = nb, 0
	}
	// Evict by moving the head: the bytes are overwritten in place below.
	if drop := r.size + len(p) - r.limit; drop > 0 {
		r.head = (r.head + drop) % len(r.buf)
		r.size -= drop
		r.start += int64(drop)
	}
	tail := (r.head + r.size) % len(r.buf)
	n := copy(r.buf[tail:], p)
	if n < len(p) {
		copy(r.buf, p[n:])
	}
	r.size += len(p)
}

// ReadFrom returns the bytes from offset up to the newest byte.
//
// from is where the returned slice actually begins; it differs from offset
// exactly when truncated is true, which tells the caller that history fell
// out of the ring and the client must resynchronise rather than append.
// An offset beyond the newest byte yields an empty slice, not an error.
func (r *Ring) ReadFrom(offset int64) (data []byte, from int64, truncated bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	from = offset
	if from < r.start {
		from = r.start
		truncated = true
	}
	if from >= r.total {
		return nil, from, truncated
	}
	i := int(from - r.start)
	out := make([]byte, r.size-i)
	n := copy(out, r.buf[(r.head+i)%len(r.buf):])
	if n < len(out) {
		copy(out[n:], r.buf)
	}
	return out, from, truncated
}

// End is the offset one past the newest byte, i.e. the cursor a client holds
// once it has seen everything.
func (r *Ring) End() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.total
}

// Start is the oldest offset still held.
func (r *Ring) Start() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.start
}
