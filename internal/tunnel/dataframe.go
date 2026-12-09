package tunnel

import (
	"encoding/binary"
	"errors"
)

// A v2 stream carries the hot traffic — a terminal's own bytes — as a binary
// WebSocket message instead of a JSON frame. The layout is fixed for the relay
// and self-describing after it:
//
//	[0]      kind         u8   1 = data
//	[1..4]   stream       u32  big-endian, the receiving side's own stream number
//	[5..12]  cursor       i64  big-endian, the byte offset the payload begins at
//	[13]     flags        u8   bit0 truncated, bit1 resync, bit2 zlib
//	[14]     session len  u8   bytes of session id that follow
//	[15..]   session      UTF-8 session id
//	[..]     bytes        the payload, uncompressed or deflate
//
// The relay reads only bytes 1–4: it rewrites the stream for the other leg and
// copies the rest untouched. Everything else is for the two endpoints, so this
// package owns the layout but not its meaning.
//
// The session id is in the header because one tunnel stream is one *machine*,
// not one session: the relayclient and the browser multiplex every shell of a
// machine over a single stream, and an output frame without a session has
// nowhere to go. It also lets an input frame name the session it types into,
// which is what the member needs to rebuild the inner protocol message.
const (
	// DataKind is the only kind a v2 data message carries today.
	DataKind uint8 = 1

	// DataHeaderFixed is the bytes before the session id: kind, stream, cursor,
	// flags and the session length. The smallest valid message needs the
	// session length byte, so ParseData rejects anything shorter.
	DataHeaderFixed = 15

	// MaxSessionID is the longest session id a data frame can name, because
	// its length is one byte.
	MaxSessionID = 255
)

// Data flags, one bit each.
const (
	// FlagTruncated says history fell out of the ring before this payload.
	FlagTruncated uint8 = 1 << 0
	// FlagResync says the receiver must reset rather than append: the bytes it
	// held are no longer a prefix of the stream.
	FlagResync uint8 = 1 << 1
	// FlagZlib says the payload is zlib-compressed.
	FlagZlib uint8 = 1 << 2
)

// ErrShortData is returned for a binary message that cannot be a data frame.
var ErrShortData = errors.New("tunnel: short data frame")

// ErrNotData is returned for a binary message that is not a data frame.
var ErrNotData = errors.New("tunnel: not a data frame")

// Data is one decoded binary message.
type Data struct {
	Stream    uint32
	Cursor    int64
	SessionID string
	Flags     uint8
	Payload   []byte
}

// Truncated reports whether the sender's ring had already dropped the bytes
// before this payload.
func (d Data) Truncated() bool { return d.Flags&FlagTruncated != 0 }

// Resync reports whether the receiver must reset its screen before appending.
func (d Data) Resync() bool { return d.Flags&FlagResync != 0 }

// Compressed reports whether the payload is zlib-compressed.
func (d Data) Compressed() bool { return d.Flags&FlagZlib != 0 }

// EncodeData builds one binary data message. It reports false when the session
// id cannot fit; the caller keeps its JSON frame in that case rather than
// truncating an id and addressing the wrong shell.
func EncodeData(stream uint32, sessionID string, cursor int64, flags uint8, payload []byte) ([]byte, bool) {
	if len(sessionID) > MaxSessionID {
		return nil, false
	}
	b := make([]byte, DataHeaderFixed+len(sessionID)+len(payload))
	b[0] = DataKind
	binary.BigEndian.PutUint32(b[1:5], stream)
	binary.BigEndian.PutUint64(b[5:13], uint64(cursor))
	b[13] = flags
	b[14] = byte(len(sessionID))
	i := copy(b[DataHeaderFixed:], sessionID)
	copy(b[DataHeaderFixed+i:], payload)
	return b, true
}

// ParseData decodes a binary message.
func ParseData(b []byte) (Data, error) {
	if len(b) < DataHeaderFixed {
		return Data{}, ErrShortData
	}
	if b[0] != DataKind {
		return Data{}, ErrNotData
	}
	n := int(b[14])
	if len(b) < DataHeaderFixed+n {
		return Data{}, ErrShortData
	}
	return Data{
		Stream:    binary.BigEndian.Uint32(b[1:5]),
		Cursor:    int64(binary.BigEndian.Uint64(b[5:13])),
		Flags:     b[13],
		SessionID: string(b[DataHeaderFixed : DataHeaderFixed+n]),
		Payload:   b[DataHeaderFixed+n:],
	}, nil
}

// DataStream reads just the stream number out of a binary message. The relay
// uses this and nothing else: it must not have to parse a frame it only routes.
func DataStream(b []byte) (uint32, bool) {
	if len(b) < 5 || b[0] != DataKind {
		return 0, false
	}
	return binary.BigEndian.Uint32(b[1:5]), true
}

// SetDataStream rewrites the stream number in place. It reports false for a
// message that is not a data frame, which the relay treats as a protocol error
// rather than forwarding something it cannot route.
func SetDataStream(b []byte, stream uint32) bool {
	if len(b) < 5 || b[0] != DataKind {
		return false
	}
	binary.BigEndian.PutUint32(b[1:5], stream)
	return true
}
