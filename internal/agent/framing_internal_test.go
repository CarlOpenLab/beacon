package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/CarlOpenLab/beacon/internal/hub"
	"github.com/CarlOpenLab/beacon/internal/protocol"
	"github.com/CarlOpenLab/beacon/internal/tunnel"
)

// capture is a stream whose frames are kept instead of sent.
func capture(v int) (*streamTransport, *[]tunnel.Frame) {
	var frames []tunnel.Frame
	tp := &streamTransport{
		id: 3,
		v:  v,
		in: make(chan inbound, 8),
		// The real stream fills the address in; here it is already there.
		sendFrame: func(ctx context.Context, f tunnel.Frame) error {
			f.T, f.Stream = tunnel.TData, 3
			frames = append(frames, f)
			return nil
		},
		done: make(chan struct{}),
	}
	return tp, &frames
}

// On a v2 stream a session's output is the terminal's own bytes behind a
// header: no JSON, no base64, and the cursor and flags survive the trip.
func TestV2OutputIsABinaryDataFrame(t *testing.T) {
	tp, frames := capture(2)
	m := protocol.Msg{
		T:         protocol.STOutput,
		SessionID: "s2",
		Cursor:    123456789,
		Data:      []byte("build ok\r\n\x1b[0m"),
		Resync:    true,
		Z:         true,
	}
	if err := tp.WriteMsg(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if len(*frames) != 1 {
		t.Fatalf("sent %d frames, want 1", len(*frames))
	}
	f := (*frames)[0]
	if !f.Binary || f.T != tunnel.TData || f.Stream != 3 {
		t.Fatalf("frame is %+v, want a binary data frame on stream 3", f)
	}
	d, err := tunnel.ParseData(f.Raw)
	if err != nil {
		t.Fatalf("the frame does not parse: %v", err)
	}
	if d.Stream != 3 || d.SessionID != "s2" || d.Cursor != 123456789 {
		t.Fatalf("header changed: %+v", d)
	}
	if !d.Resync() || !d.Compressed() || d.Truncated() {
		t.Fatalf("flags changed: %+v", d)
	}
	if string(d.Payload) != string(m.Data) {
		t.Fatalf("payload = %q, want %q", d.Payload, m.Data)
	}
}

// Everything that is not a session's output stays JSON on a v2 stream: the
// stream is a session, and only one kind of frame is worth a binary channel.
func TestV2KeepsOtherFramesAsJSON(t *testing.T) {
	tp, frames := capture(2)
	role := protocol.Msg{T: protocol.STRole, SessionID: "s2", Role: protocol.RoleController, Epoch: 7}
	if err := tp.WriteMsg(context.Background(), role); err != nil {
		t.Fatal(err)
	}
	f := (*frames)[0]
	if f.Binary {
		t.Fatal("a role frame was sent as binary")
	}
	var got protocol.Msg
	if err := json.Unmarshal(f.Payload, &got); err != nil {
		t.Fatalf("role frame is not JSON: %v", err)
	}
	if got.T != protocol.STRole || got.Role != protocol.RoleController || got.Epoch != 7 {
		t.Fatalf("role frame changed: %+v", got)
	}
}

// A v1 stream is exactly what it always was, whatever the frame.
func TestV1OutputStaysJSON(t *testing.T) {
	tp, frames := capture(1)
	out := protocol.Msg{T: protocol.STOutput, SessionID: "s2", Cursor: 5, Data: []byte("x")}
	if err := tp.WriteMsg(context.Background(), out); err != nil {
		t.Fatal(err)
	}
	f := (*frames)[0]
	if f.Binary {
		t.Fatal("a v1 stream sent binary")
	}
	var got protocol.Msg
	if err := json.Unmarshal(f.Payload, &got); err != nil {
		t.Fatalf("v1 output is not JSON: %v", err)
	}
	if got.T != protocol.STOutput || string(got.Data) != "x" || got.Cursor != 5 {
		t.Fatalf("v1 output changed: %+v", got)
	}
}

// What a client types comes back as the frame the hub already handles, with
// the session the header names and the compressed flag it carried.
func TestReadMsgTurnsBinaryIntoInput(t *testing.T) {
	tp, _ := capture(2)
	raw, _ := tunnel.EncodeData(3, "s9", 0, tunnel.FlagZlib, []byte("compressed"))
	d, err := tunnel.ParseData(raw)
	if err != nil {
		t.Fatal(err)
	}
	tp.push(inbound{data: &d})

	m, err := tp.ReadMsg(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if m.T != protocol.CTInput || m.SessionID != "s9" || !m.Z || string(m.Data) != "compressed" {
		t.Fatalf("binary input became %+v", m)
	}
}

// A JSON frame and a broken one take the two paths the hub distinguishes: the
// first is delivered, the second is an ErrBadFrame the link survives.
func TestReadMsgKeepsJSONAndMarksBadFrames(t *testing.T) {
	tp, _ := capture(2)
	payload, _ := json.Marshal(protocol.Msg{T: protocol.CTResize, SessionID: "s1", Cols: 80, Rows: 24})
	tp.push(inbound{payload: payload})
	m, err := tp.ReadMsg(context.Background())
	if err != nil || m.T != protocol.CTResize || m.Cols != 80 {
		t.Fatalf("JSON frame = %+v, %v", m, err)
	}

	tp.push(inbound{payload: []byte("{not json")})
	_, err = tp.ReadMsg(context.Background())
	if !errors.Is(err, hub.ErrBadFrame) {
		t.Fatalf("a broken frame gave %v, want ErrBadFrame", err)
	}
}
