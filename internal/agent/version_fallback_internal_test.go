package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/CarlOpenLab/beacon/internal/hub"
	"github.com/CarlOpenLab/beacon/internal/tunnel"
)

// An old relay predates the version field and refuses a hello that is not its
// own version 1. The agent must notice, drop to v1 and stay connected: v2 is a
// speed-up, not a requirement, and a daemon that keeps retrying at v2 against
// an old relay would be a machine that never comes online after an upgrade in
// the wrong order.
func TestTheAgentFallsBackToV1ForAnOldRelay(t *testing.T) {
	seen := make(chan int, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, rq *http.Request) {
		conn, err := websocket.Accept(w, rq, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := rq.Context()
		_, b, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var hello tunnel.Frame
		if json.Unmarshal(b, &hello) != nil {
			return
		}
		seen <- hello.V
		if hello.V != 1 {
			out, _ := json.Marshal(tunnel.Frame{T: tunnel.TError, Code: tunnel.ErrBadRequest,
				Message: "unsupported tunnel version"})
			_ = conn.Write(ctx, websocket.MessageText, out)
			return
		}
		out, _ := json.Marshal(tunnel.Frame{T: tunnel.TAgentWelcome, V: 1})
		_ = conn.Write(ctx, websocket.MessageText, out)
		<-ctx.Done()
	}))
	defer srv.Close()

	a, err := New(Config{
		URL:        "ws" + strings.TrimPrefix(srv.URL, "http"),
		DeviceID:   "dev",
		Secret:     "secret",
		Hub:        hub.New(hub.Options{}),
		MinBackoff: 5 * time.Millisecond,
		MaxBackoff: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = a.Run(ctx) }()

	deadline := time.After(10 * time.Second)
	var versions []int
	for len(versions) < 2 {
		select {
		case v := <-seen:
			versions = append(versions, v)
		case <-deadline:
			t.Fatalf("saw hellos %v, want a v2 attempt followed by a v1 one", versions)
		}
	}
	if versions[0] != 2 || versions[1] != 1 {
		t.Fatalf("hellos were %v, want [2 1]", versions)
	}
	if got := a.version.Load(); got != 1 {
		t.Fatalf("agent kept advertising v%d, want 1", got)
	}
}
