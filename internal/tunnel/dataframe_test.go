package tunnel

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

// The binary frame is a fixed header and the terminal's own bytes. It is what
// the whole v2 change is for: no base64, and the relay needs nothing but the
// four stream bytes to route it.
func TestDataRoundTrip(t *testing.T) {
	r := rand.New(rand.NewPCG(71, 72))
	sessions := []string{"s1", "s2", "", "a-very-long-session-identifier", string(make([]byte, 0))}
	cursors := []int64{0, 1, 1 << 20, 1 << 32, 1<<63 - 1, -(1 << 40)}
	for i := range 2000 {
		session := sessions[r.IntN(len(sessions))]
		cursor := cursors[r.IntN(len(cursors))]
		flags := uint8(r.UintN(8))
		payload := make([]byte, r.IntN(4096))
		for j := range payload {
			payload[j] = byte(r.UintN(256))
		}
		b, ok := EncodeData(uint32(r.Uint32()), session, cursor, flags, payload)
		if !ok {
			t.Fatalf("case %d: refused session %q", i, session)
		}
		d, err := ParseData(b)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if d.SessionID != session || d.Cursor != cursor || d.Flags != flags {
			t.Fatalf("case %d: got session %q cursor %d flags %d, want %q %d %d",
				i, d.SessionID, d.Cursor, d.Flags, session, cursor, flags)
		}
		if !bytes.Equal(d.Payload, payload) {
			t.Fatalf("case %d: payload changed", i)
		}
	}
}

// A session id longer than its one-byte length is refused rather than
// truncated: half an id addresses a different shell.
func TestDataRefusesAnOverlongSession(t *testing.T) {
	long := make([]byte, MaxSessionID+1)
	for i := range long {
		long[i] = 's'
	}
	if _, ok := EncodeData(1, string(long), 0, 0, nil); ok {
		t.Fatal("a session id longer than one length byte was accepted")
	}
}

// The relay's whole job on a binary message is the stream rewrite. Everything
// after it must stay byte-for-byte identical, including the session id it never
// reads.
func TestSetDataStreamKeepsTheRest(t *testing.T) {
	payload := []byte("the terminal's own bytes\x00\xff\x1b[2J")
	b, _ := EncodeData(7, "s12", 9876543210, FlagZlib|FlagResync, payload)
	before, _ := ParseData(b)
	if !SetDataStream(b, 9) {
		t.Fatal("SetDataStream refused a data frame")
	}
	after, err := ParseData(b)
	if err != nil {
		t.Fatal(err)
	}
	if after.Stream != 9 {
		t.Fatalf("stream = %d, want 9", after.Stream)
	}
	if after.SessionID != before.SessionID || after.Cursor != before.Cursor || after.Flags != before.Flags {
		t.Fatalf("the rewrite changed more than the stream: %+v -> %+v", before, after)
	}
	if !bytes.Equal(after.Payload, before.Payload) {
		t.Fatal("the rewrite changed the payload")
	}
	if stream, ok := DataStream(b); !ok || stream != 9 {
		t.Fatalf("DataStream = %d %v, want 9 true", stream, ok)
	}
}

// Anything that cannot be a data frame is an error rather than a guess, which
// is the one new failure mode the version adds.
func TestParseDataRejectsMalformed(t *testing.T) {
	cases := [][]byte{
		nil,
		{DataKind},
		{DataKind, 0, 0, 0},
		{0, 0, 0, 0, 1}, // not a data kind
	}
	for i, b := range cases {
		if _, err := ParseData(b); err == nil {
			t.Fatalf("case %d: parsed %v", i, b)
		}
		if _, ok := DataStream(b); ok {
			t.Fatalf("case %d: DataStream accepted %v", i, b)
		}
		if SetDataStream(b, 1) {
			t.Fatalf("case %d: SetDataStream accepted %v", i, b)
		}
	}
	// A frame the relay can route is not necessarily one an endpoint can read:
	// the relay needs only the stream, and forwarding is its whole job. The
	// missing session length is the receiving end's error, not the relay's.
	short := []byte{DataKind, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	if _, err := ParseData(short); err == nil {
		t.Fatal("a frame without a session length was parsed")
	}
	if stream, ok := DataStream(short); !ok || stream != 1 {
		t.Fatalf("the relay cannot route a frame it only needs five bytes of: %d %v", stream, ok)
	}
	// A frame whose session length runs past its end is short, not a session
	// made of whatever followed.
	b, _ := EncodeData(1, "s1", 0, 0, nil)
	b[14] = 9
	if _, err := ParseData(b); err == nil {
		t.Fatal("a session length past the end was accepted")
	}
}

// The change exists for this number. A full output frame must cost the bytes
// themselves plus a header, not a base64 of a base64; anything over 1.05× means
// the encoding drifted back toward the thing it replaced.
func TestBinaryFramingStaysWithinFivePercent(t *testing.T) {
	data := bytes.Repeat([]byte("a"), 16384)
	b, ok := EncodeData(7, "s2", 1234567, FlagZlib|FlagResync, data)
	if !ok {
		t.Fatal("could not encode a 16 KiB output frame")
	}
	if ratio := float64(len(b)) / float64(len(data)); ratio > 1.05 {
		t.Fatalf("a %d-byte frame is %d bytes on the wire (%.3fx, want <= 1.05x)",
			len(data), len(b), ratio)
	}
}
