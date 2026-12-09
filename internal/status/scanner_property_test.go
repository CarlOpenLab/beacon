package status

import (
	"math/rand/v2"
	"reflect"
	"testing"
	"time"
)

// The scanner is what turns a byte pipe into state, and a byte pipe delivers
// its bytes in whatever pieces the program and the kernel happened to write:
// an OSC sequence can be split anywhere. Two properties make the tracker's
// answers independent of that: the events a stream produces are the same
// however it is cut into reads, and the events of a prefix of a stream are a
// prefix of the events of the whole — so nothing a program has already said is
// ever unsaid by a read boundary.
func TestScannerSplitInvariance(t *testing.T) {
	pieces := [][]byte{
		[]byte("ordinary output, words and numbers 12345\r\n"),
		[]byte("\x1b]0;a title\x07"),
		[]byte("\x1b]2;another title\x1b\\"),
		[]byte("\x1b]7501;state=working:progress=40\x1b\\"),
		[]byte("\x1b]7501;state=blocked:kind=permission:msg=aGVsbG8=\x07"),
		[]byte("\x1b]7501;state=done\x1b\\"),
		[]byte("\x1b]133;A\x1b\\"),
		[]byte("\x1b]133;C\x07"),
		[]byte("\x1b]133;D;1\x1b\\"),
		[]byte("\x1b]133;D\x1b\\"),
		[]byte("\x1b]7;file:///tmp/a%20b\x1b\\"),
		[]byte("\x1b]9;4;1;50\x07"),
		[]byte("\x1b]9;4;0\x07"),
		[]byte("\x1b]9;a notification\x07"),
		[]byte("\x07"),
		[]byte("\x1b[31mred\x1b[0m"),
		[]byte("❯ prompt "), // a three-byte character whose middle byte is C1 OSC
		[]byte("\x1b]0;never terminated"),
		[]byte("\x1b]999;unknown\x07"),
		[]byte("\x1b]133;P;k=v\x1b\\"),
		[]byte("\x1b"),
		[]byte("\x1b]"),
	}
	r := rand.New(rand.NewPCG(21, 22))

	for i := range 600 {
		var stream []byte
		for range 1 + r.IntN(12) {
			stream = append(stream, pieces[r.IntN(len(pieces))]...)
		}
		want := scanAll(stream)

		// The same stream, cut into reads at arbitrary places.
		var got []event
		var s scanner
		for rest := stream; len(rest) > 0; {
			n := 1 + r.IntN(len(rest))
			s.scan(rest[:n], func(ev event) { got = append(got, ev) })
			rest = rest[n:]
		}
		if !sameEvents(got, want) {
			t.Fatalf("case %d: splitting the stream changed its events\n stream: %q\n split:  %v\n whole:  %v", i, stream, got, want)
		}

		// A prefix of the stream says a prefix of what the stream says.
		cut := r.IntN(len(stream) + 1)
		pre := scanAll(stream[:cut])
		if len(pre) > len(want) || !sameEvents(pre, want[:len(pre)]) {
			t.Fatalf("case %d: the first %d bytes produced %v, which is not a prefix of %v", i, cut, pre, want)
		}
	}
}

// A stream of text with nothing in it that can start a sequence produces
// nothing, however it is cut: the common case, and the one a build log is made
// of.
func TestScannerIgnoresText(t *testing.T) {
	r := rand.New(rand.NewPCG(31, 32))
	for i := range 200 {
		p := make([]byte, 1+r.IntN(4096))
		for j := range p {
			p[j] = byte(0x20 + r.IntN(0x5f)) // printable ASCII, no ESC and no BEL
		}
		var s scanner
		n := 0
		s.scan(p, func(event) { n++ })
		if n != 0 {
			t.Fatalf("case %d: %d events from text", i, n)
		}
	}
}

// An OSC longer than the scanner keeps is followed to its end and dropped,
// rather than being read as the start of the next one.
func TestScannerSkipsAnOverlongOSC(t *testing.T) {
	long := append([]byte("\x1b]0;"), make([]byte, maxOSC+100)...)
	for j := range long[len("\x1b]0;"):] {
		long[len("\x1b]0;")+j] = 'x'
	}
	stream := append(append([]byte{}, long...), []byte("\x1b]2;after\x07")...)
	var s scanner
	var titles []string
	s.scan(stream, func(ev event) {
		if ev.kind == evTitle {
			titles = append(titles, ev.text)
		}
	})
	if len(titles) != 1 || titles[0] != "after" {
		t.Fatalf("titles = %q, want [after]", titles)
	}
}

func scanAll(p []byte) []event {
	var s scanner
	var out []event
	s.scan(p, func(ev event) { out = append(out, ev) })
	return out
}

// sameEvents compares events with the wall-clock stamp the ConEmu notification
// carries zeroed: it is when the relay saw the sequence, not what it said.
func sameEvents(a, b []event) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		a[i].report.at, b[i].report.at = time.Time{}, time.Time{}
		if !reflect.DeepEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}
