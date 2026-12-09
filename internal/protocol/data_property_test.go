package protocol

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

// CapDeflate is negotiated, so both ends agree the bytes a frame carries are
// zlib — and the hub inflates what a client sent before anything reads it,
// under a ceiling so a hostile peer cannot make the process allocate without
// limit. Two properties: whatever Deflate produces inflates back to exactly
// what went in, and Inflate never returns more than the limit it was given,
// whatever it is handed.
func TestDeflateInflateRoundTrip(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	sizes := []int{0, 1, 2, 255, 256, 257, 4096, 1 << 16, 1 << 20}

	for i := range 600 {
		n := sizes[r.IntN(len(sizes))]
		b := make([]byte, n)
		switch r.IntN(3) {
		case 0: // text with long repeats, which is what terminal output is
			for j := range b {
				b[j] = byte('a' + r.IntN(26))
			}
		case 1: // incompressible
			for j := range b {
				b[j] = byte(r.UintN(256))
			}
		case 2: // a repeating pattern
			for j := range b {
				b[j] = byte(j % 7)
			}
		}

		z, err := Deflate(b)
		if err != nil {
			t.Fatalf("case %d: Deflate(%d bytes): %v", i, n, err)
		}
		out, err := Inflate(z, MaxDataInflate)
		if err != nil {
			t.Fatalf("case %d: Inflate of %d bytes: %v", i, n, err)
		}
		if !bytes.Equal(out, b) {
			t.Fatalf("case %d: %d bytes in, %d out, and they differ", i, n, len(out))
		}

		// A ceiling below the size is refused rather than silently truncating:
		// a frame that expands past what the reader allows is a frame it must
		// not act on. (A limit of zero or less means "the default ceiling", so
		// the smallest limit worth testing is one byte.)
		if n > 1 {
			if out, err := Inflate(z, n-1); err == nil {
				t.Fatalf("case %d: Inflate produced %d bytes under a limit of %d", i, len(out), n-1)
			}
		}
		// And a ceiling at the size is not.
		if out, err := Inflate(z, n); err != nil || !bytes.Equal(out, b) {
			t.Fatalf("case %d: Inflate under a limit of exactly %d: %d bytes, %v", i, n, len(out), err)
		}
	}
}

// A frame that is not zlib at all — a peer that names the capability and then
// sends something else, or a corrupted frame — is an error, never a panic and
// never more bytes than the limit.
func TestInflateRejectsGarbage(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	for i := range 3000 {
		z := make([]byte, r.IntN(96))
		for j := range z {
			z[j] = byte(r.UintN(256))
		}
		if len(z) >= 2 && r.IntN(4) == 0 {
			// A valid zlib header with a body that is not deflate.
			z[0], z[1] = 0x78, 0x9c
		}
		out, err := Inflate(z, 1024)
		if err == nil && len(out) > 1024 {
			t.Fatalf("case %d: Inflate returned %d bytes under a limit of 1024", i, len(out))
		}
	}
}
