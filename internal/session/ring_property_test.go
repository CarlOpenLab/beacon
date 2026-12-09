package session

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

// The ring is what a reconnecting client resumes on: it holds the last `limit`
// bytes a program wrote, in an offset space that never resets, and ReadFrom
// hands back exactly the gap between a cursor and the newest byte. The model
// here is the stream itself — every byte ever written, in order — and the ring
// is checked against it after every write, from cursors all over the stream.
//
// This is the contract the hub's replay and the resume path are built on (see
// protocol.MaxOutputChunk and the cursor on an output frame): a client that
// says "give me everything after N" must get exactly the bytes after N, and
// must be told when N is no longer held.
func TestRingMatchesTheStream(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	limits := []int{1, 2, 3, 7, 64, 1000, 4096, 1 << 20}

	// Enough shapes to cover the boundaries; the largest limit is a megabyte,
	// and six ReadFrom copies per write, so hundreds of rounds turn the race
	// job into minutes of pure copying without finding anything new.
	for i := range 80 {
		limit := limits[r.IntN(len(limits))]
		ring := NewRing(limit)
		var stream []byte

		for range 40 {
			var n int
			switch r.IntN(10) {
			case 0:
				n = 0
			case 1:
				n = 1
			case 2:
				n = limit - 1
			case 3:
				n = limit
			case 4:
				n = limit + 1
			case 5:
				n = 2 * limit
			case 6:
				n = 3*limit + 1
			case 7:
				n = 1 + r.IntN(limit)
			default:
				n = r.IntN(limit + 1)
			}
			p := make([]byte, n)
			for j := range p {
				p[j] = byte(r.UintN(256))
			}
			ring.Write(p)
			stream = append(stream, p...)

			end := int64(len(stream))
			start := max(int64(0), end-int64(limit))
			if got := ring.End(); got != end {
				t.Fatalf("case %d: End() = %d, want %d (limit %d)", i, got, end, limit)
			}
			if got := ring.Start(); got != start {
				t.Fatalf("case %d: Start() = %d, want %d (limit %d)", i, got, start, limit)
			}

			// A cursor anywhere in or just outside the stream's range: one the
			// client has, one that fell out of the ring, one before the stream
			// began, one past its end.
			cursors := []int64{start, end, end + 1 + int64(r.IntN(100)), -1 - int64(r.IntN(100)),
				int64(r.IntN(len(stream) + 1)), int64(r.IntN(len(stream) + 1))}
			for _, cursor := range cursors {
				data, from, truncated := ring.ReadFrom(cursor)
				wantFrom := max(cursor, start)
				wantTruncated := cursor < start
				if from != wantFrom || truncated != wantTruncated {
					t.Fatalf("case %d: ReadFrom(%d) = from %d truncated %v, want from %d truncated %v",
						i, cursor, from, truncated, wantFrom, wantTruncated)
				}
				// A cursor past the newest byte yields nothing, not a slice
				// of the stream that does not exist yet.
				var want []byte
				if wantFrom < end {
					want = stream[wantFrom:]
				}
				if !bytes.Equal(data, want) {
					t.Fatalf("case %d: ReadFrom(%d) returned %d bytes, want the %d after %d (limit %d)",
						i, cursor, len(data), len(want), wantFrom, limit)
				}
				// What a client does next: ask again from where it was left. The
				// gap is empty, so it gets nothing and is not told to resync.
				if from+int64(len(data)) == end {
					again, againFrom, againTruncated := ring.ReadFrom(end)
					if len(again) != 0 || againFrom != end || againTruncated {
						t.Fatalf("case %d: a caught-up client reading again got %d bytes from %d truncated %v",
							i, len(again), againFrom, againTruncated)
					}
				}
			}
		}
	}
}

// Reading from the end of a ring that has never been written, and from a ring
// whose limit is not positive, are the two degenerate shapes a test fixture
// and a zero-value Options can produce.
func TestRingDegenerate(t *testing.T) {
	empty := NewRing(0) // a non-positive limit falls back to 4096
	if got := empty.Start(); got != 0 {
		t.Fatalf("Start() = %d on an empty ring", got)
	}
	data, from, truncated := empty.ReadFrom(0)
	if len(data) != 0 || from != 0 || truncated {
		t.Fatalf("ReadFrom(0) on an empty ring = %q from %d truncated %v", data, from, truncated)
	}
	empty.Write([]byte("abc"))
	if data, _, _ = empty.ReadFrom(0); string(data) != "abc" {
		t.Fatalf("ReadFrom(0) = %q, want \"abc\"", data)
	}
}
