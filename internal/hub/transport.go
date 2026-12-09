package hub

import (
	"context"
	"errors"

	"github.com/coder/websocket"

	"github.com/CarlOpenLab/beacon/internal/protocol"
)

// Transport is the link one client speaks over. Each Read returns exactly one
// frame; each Write sends exactly one.
//
// ServeHTTP uses a WebSocket. The relay agent supplies an in-process pipe
// instead, so a viewer sitting behind a public relay attaches to this hub
// through the very same path a local browser takes — the hub never learns
// whether the client is next to it or across the internet. That keeps one
// copy of the control arbitration instead of one per transport.
type Transport interface {
	Read(ctx context.Context) ([]byte, error)
	Write(ctx context.Context, b []byte) error
	Ping(ctx context.Context) error
	Close(reason string) error
}

// MsgReader is a Transport that decodes its own wire. A remote stream uses it
// to carry a terminal's output as raw bytes while every other frame stays
// JSON; the hub gives it the same protocol.Msg either way. Read returning an
// error wrapped around ErrBadFrame means the bytes arrived but could not be
// read — the link is fine, and the hub answers with a protocol error rather
// than hanging up.
type MsgReader interface {
	ReadMsg(ctx context.Context) (protocol.Msg, error)
}

// MsgWriter is the other half: a transport that decides how a message is put
// on its wire. A remote stream writes output frames as binary and everything
// else as JSON. Order is the hub's, not the transport's: this is called from
// the one goroutine that drains the client's outbound queue.
type MsgWriter interface {
	WriteMsg(ctx context.Context, m protocol.Msg) error
}

// ErrBadFrame marks a frame that arrived but did not decode. A transport wraps
// it so the hub can answer with an error frame instead of closing a link that
// is working.
var ErrBadFrame = errors.New("hub: malformed frame")

// wsTransport adapts a WebSocket connection to Transport.
type wsTransport struct {
	conn *websocket.Conn
}

func (t wsTransport) Read(ctx context.Context) ([]byte, error) {
	_, data, err := t.conn.Read(ctx)
	return data, err
}

func (t wsTransport) Write(ctx context.Context, b []byte) error {
	return t.conn.Write(ctx, websocket.MessageText, b)
}

func (t wsTransport) Ping(ctx context.Context) error { return t.conn.Ping(ctx) }

func (t wsTransport) Close(reason string) error {
	return t.conn.Close(websocket.StatusNormalClosure, reason)
}
