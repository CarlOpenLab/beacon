// Package tunnel is the wire format between a relay and the things that talk
// to it: fleet members (which run a hub) and clients (which drive one).
//
// It is deliberately thin. The relay routes streams and never looks inside
// what it carries — not a JSON frame, not the bytes after a binary header — so
// the session protocol in internal/protocol rides through it untouched, and a
// feature added to the hub tomorrow needs no relay change.
//
// Version 1 carries every message as JSON on a text frame. Version 2 moves the
// one payload that scales with the user — a terminal's output — onto binary
// messages laid out in dataframe.go; everything else stays JSON. A stream uses
// v2 only when both of its ends advertised it, so a mixed fleet keeps working
// and gets faster as it upgrades (see docs/tunnel-payload-v2.md).
package tunnel

import "github.com/CarlOpenLab/beacon/internal/protocol"

// Version is the tunnel protocol version this build advertises: in
// agent.hello, in a client's auth frame, and back in agent.welcome. The
// version a stream actually uses is the lower of its two ends', decided by the
// relay and carried on open and accept.
const Version = 2

// Discriminators.
const (
	// Member -> relay.
	TAgentHello   = "agent.hello"
	TAgentWelcome = "agent.welcome" // relay -> member

	// Client -> relay.
	TAuth     = "auth"     // client -> relay; required as the first frame
	TAuthOK   = "auth.ok"  // relay -> client, once the token checks out
	TMachines = "machines" // relay -> client; also pushed on presence change
	TOpen     = "open"     // client -> relay -> member
	TAccept   = "accept"   // relay -> client, sent when Open is routed
	TData     = "data"     // both directions
	TClose    = "close"    // both directions
	TError    = "error"
)

// AuthTimeoutMS bounds how long a client socket may stay unauthenticated before
// the relay closes it. A relay faces the open internet; it cannot let idle
// sockets accumulate.
//
// The credential arrives in an Auth frame rather than in the URL on purpose: a
// browser cannot set headers on a WebSocket, and a query string ends up in
// access logs, proxy logs and browser history — the last places a fleet
// password should be.
const AuthTimeoutMS = 5000

// Error codes. Stable identifiers; clients branch on them.
const (
	ErrUnauthorized   = "unauthorized"
	ErrBadRequest     = "bad_request"
	ErrNoMachine      = "no_machine"
	ErrMachineOffline = "machine_offline"
	ErrStreamLimit    = "stream_limit"
)

// Frame is one tunnel message.
//
// Stream is scoped to the connection it is sent on, not to the machine: the
// relay hands each client stream its own member-side number and translates, so
// neither peer has to reason about another peer's identifiers.
type Frame struct {
	T string `json:"t"`
	V int    `json:"v,omitempty"`

	// Routing (open/data/close).
	Machine string `json:"machine,omitempty"`
	Stream  uint32 `json:"stream,omitempty"`

	// The inner protocol.Msg, opaque to the relay. []byte so encoding/json
	// base64s it — the same reason protocol.Msg.Data is []byte.
	Payload []byte `json:"payload,omitempty"`

	// Auth. Only ever populated in a client's first frame; the relay strips it
	// and never forwards it toward a member.
	Token string `json:"token,omitempty"`

	// Registry (machines, agent.hello).
	Machines    []Machine     `json:"machines,omitempty"`
	MachineID   string        `json:"machineId,omitempty"`
	MachineName string        `json:"machineName,omitempty"`
	Host        protocol.Host `json:"host,omitempty"`

	// error
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`

	// Binary and Raw are the relay's own carrier for a v2 data message: the
	// frame was read as a binary WebSocket message rather than JSON, and Raw is
	// its bytes with the stream already rewritten for the other leg. They never
	// appear on the wire as JSON fields.
	Binary bool   `json:"-"`
	Raw    []byte `json:"-"`
}

// Machine is one fleet member as the relay knows it. Online flips as members
// come and go; the relay pushes a fresh list every time it does.
type Machine struct {
	ID     string        `json:"id"`
	Name   string        `json:"name,omitempty"`
	Host   protocol.Host `json:"host"`
	Online bool          `json:"online"`
}
