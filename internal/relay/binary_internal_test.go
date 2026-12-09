package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/CarlOpenLab/beacon/internal/tunnel"
)

// A binary data frame is routed by its four stream bytes and forwarded as it
// is: the relay must not transcode it, and it must not lose the session,
// cursor or flags the endpoints put after them.
func TestABinaryDataFrameCrossesTheRelayUnchanged(t *testing.T) {
	_, url := wireRelay(t)
	m := dialWireMember(t, url, 2)
	c := dialWireClient(t, url, true, 2)
	t.Cleanup(func() { _ = m.Close(); _ = c.Close() })

	m.send(t, tunnel.Frame{T: tunnel.TAgentHello, V: 2, MachineID: "dev", MachineName: "dev"})
	m.wait(t, func(f tunnel.Frame) bool { return f.T == tunnel.TAgentWelcome }, "welcome")
	c.wait(t, func(f tunnel.Frame) bool { return f.T == tunnel.TMachines }, "machines")

	c.send(t, tunnel.Frame{T: tunnel.TOpen, Machine: "dev", Stream: 4})
	opened := m.wait(t, func(f tunnel.Frame) bool { return f.T == tunnel.TOpen }, "open")
	accepted := c.wait(t, func(f tunnel.Frame) bool { return f.T == tunnel.TAccept }, "accept")
	if opened.V != 2 || accepted.V != 2 {
		t.Fatalf("a v2 member and a v2 client agreed on v=%d/%d, want 2", opened.V, accepted.V)
	}

	payload := []byte("ls\r\n\x1b[32mok\x1b[0m\r\n\x00\xff")
	raw, _ := tunnel.EncodeData(opened.Stream, "s7", 1<<33+5, tunnel.FlagResync|tunnel.FlagZlib, payload)
	m.sendBinary(t, raw)

	got := c.wait(t, func(f tunnel.Frame) bool { return f.T == tunnel.TData }, "data")
	if !got.Binary {
		t.Fatal("the relay delivered a binary data frame as text")
	}
	d, err := tunnel.ParseData(got.Raw)
	if err != nil {
		t.Fatalf("the forwarded frame does not parse: %v", err)
	}
	if d.Stream != 4 {
		t.Fatalf("stream = %d, want the client's own 4", d.Stream)
	}
	if d.SessionID != "s7" || d.Cursor != 1<<33+5 || !d.Resync() || !d.Compressed() {
		t.Fatalf("the relay changed the header: %+v", d)
	}
	if !bytes.Equal(d.Payload, payload) {
		t.Fatalf("the relay changed the payload: %q", d.Payload)
	}

	// And the other way: the member sees its own stream number, the payload
	// untouched.
	back, _ := tunnel.EncodeData(4, "s7", 9, 0, []byte("k"))
	c.sendBinary(t, back)
	toMember := m.wait(t, func(f tunnel.Frame) bool { return f.T == tunnel.TData }, "data to member")
	if !toMember.Binary {
		t.Fatal("the relay delivered a binary data frame to the member as text")
	}
	dm, err := tunnel.ParseData(toMember.Raw)
	if err != nil {
		t.Fatalf("member frame does not parse: %v", err)
	}
	if dm.Stream != opened.Stream {
		t.Fatalf("member stream = %d, want %d", dm.Stream, opened.Stream)
	}
	if string(dm.Payload) != "k" || dm.SessionID != "s7" {
		t.Fatalf("member frame changed: %+v", dm)
	}
}

// The stream's version is the lower of its two ends'. An old member, an old
// client, or both make a v1 stream; only two v2 ends make a v2 one. This is
// what lets a mixed fleet upgrade in any order.
func TestTheStreamUsesTheLowerOfBothVersions(t *testing.T) {
	cases := []struct {
		member, client int
		want           int
	}{
		{1, 1, 1},
		{2, 1, 1},
		{1, 2, 1},
		{2, 2, 2},
	}
	for _, tc := range cases {
		name := "member" + strconv.Itoa(tc.member) + "client" + strconv.Itoa(tc.client)
		t.Run(name, func(t *testing.T) {
			_, url := wireRelay(t)
			m := dialWireMember(t, url, tc.member)
			c := dialWireClient(t, url, true, tc.client)
			t.Cleanup(func() { _ = m.Close(); _ = c.Close() })

			m.send(t, tunnel.Frame{T: tunnel.TAgentHello, V: tc.member, MachineID: "dev"})
			m.wait(t, func(f tunnel.Frame) bool { return f.T == tunnel.TAgentWelcome }, "welcome")
			c.wait(t, func(f tunnel.Frame) bool { return f.T == tunnel.TMachines }, "machines")

			c.send(t, tunnel.Frame{T: tunnel.TOpen, Machine: "dev", Stream: 1})
			opened := m.wait(t, func(f tunnel.Frame) bool { return f.T == tunnel.TOpen }, "open")
			accepted := c.wait(t, func(f tunnel.Frame) bool { return f.T == tunnel.TAccept }, "accept")
			if opened.V != tc.want || accepted.V != tc.want {
				t.Fatalf("open v=%d accept v=%d, want %d", opened.V, accepted.V, tc.want)
			}
		})
	}
}

// --------------------------------------------------------------- wire peers

func wireRelay(t *testing.T) (*Relay, string) {
	t.Helper()
	r, err := New(Config{
		Devices:     map[string]string{"dev": "secret", "other": "other-secret"},
		ClientToken: "client-token",
	})
	if err != nil {
		t.Fatalf("relay: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/relay/agent", r.ServeAgent)
	mux.HandleFunc("/relay/client", r.ServeClient)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return r, "ws" + strings.TrimPrefix(ts.URL, "http")
}

type wirePeer struct {
	t    *testing.T
	conn *websocket.Conn
}

func (p *wirePeer) Close() error { return p.conn.Close(websocket.StatusNormalClosure, "done") }

func (p *wirePeer) send(t *testing.T, f tunnel.Frame) {
	t.Helper()
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.conn.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatalf("write %s: %v", f.T, err)
	}
}

func (p *wirePeer) sendBinary(t *testing.T, b []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.conn.Write(ctx, websocket.MessageBinary, b); err != nil {
		t.Fatalf("write binary: %v", err)
	}
}

// wait reads until pred matches, ignoring the frames a link carries on its own
// (roster pushes, role frames). A peer that sends nothing matching within the
// deadline fails the test.
func (p *wirePeer) wait(t *testing.T, pred func(tunnel.Frame) bool, what string) tunnel.Frame {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for {
		f, err := readFrame(ctx, p.conn)
		if err != nil {
			t.Fatalf("waiting for %s: %v", what, err)
		}
		if pred(f) {
			return f
		}
	}
}

func dialWireMember(t *testing.T, url string, v int) *wirePeer {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	opts := &websocket.DialOptions{HTTPHeader: http.Header{}}
	opts.HTTPHeader.Set("Authorization", "Bearer dev:secret")
	conn, _, err := websocket.Dial(ctx, url+"/relay/agent", opts)
	if err != nil {
		t.Fatalf("dial member: %v", err)
	}
	return &wirePeer{t: t, conn: conn}
}

// dialWireClient connects the way a browser does when viaFrame is true, so the
// version can ride in the auth frame; a header-authenticated client has no way
// to say it and speaks v1.
func dialWireClient(t *testing.T, url string, viaFrame bool, v int) *wirePeer {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	opts := &websocket.DialOptions{HTTPHeader: http.Header{}}
	if !viaFrame {
		opts.HTTPHeader.Set("Authorization", "Bearer client-token")
	}
	conn, _, err := websocket.Dial(ctx, url+"/relay/client", opts)
	if err != nil {
		t.Fatalf("dial client: %v", err)
	}
	p := &wirePeer{t: t, conn: conn}
	if viaFrame {
		p.send(t, tunnel.Frame{T: tunnel.TAuth, Token: "client-token", V: v})
		p.wait(t, func(f tunnel.Frame) bool { return f.T == tunnel.TAuthOK }, "auth.ok")
	}
	return p
}
