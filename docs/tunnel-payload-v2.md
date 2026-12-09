# Tunnel payload v2: a data channel that does not encode terminal bytes

**Status: built.** The measurements and the compatibility rules below are the
ones the code implements; `internal/tunnel/dataframe.go` is the layout, and the
relay, member and both clients speak it. `TestBinaryFramingStaysWithinFivePercent`
holds the number the change exists for.

## The problem, in one number

One frame of PTY output carries 16 KiB (see `protocol.MaxOutputChunk`). It used
to cost **29,291 bytes on the wire — 1.788×**. A 10 MB build log therefore moved
about 17.9 MB through the relay, and the relay pays for it.

```
                     bytes   ratio
terminal bytes       16384   1.000
inner Msg JSON       21906   1.337   ← Data is []byte, so JSON base64s it
v1 tunnel frame      29291   1.788   ← Payload is []byte, so JSON base64s it again
v2 binary frame      16413   1.002   ← neither
```

There are three layers and, in v1, two base64s:

```
[ WebSocket text frame
  { "t":"data", "stream":7,
    "payload": "<base64>",          ← tunnel.Frame.Payload []byte
  } ]                                  of ↓
    { "t":"output", "sessionId":"s2", "cursor":12, "data":"<base64>" }   ← protocol.Msg.Data []byte
```

v2 removes both for the one payload that scales with the user. Every other
frame — hello, attach, role, list, error — stays JSON, because it is small and
rare and because the stream still has to carry it.

## What v2 is

A v2 stream carries terminal bytes in a **binary WebSocket message**:

```
[0]      kind         u8   1 = data
[1..4]   stream       u32  big-endian, the receiving side's own stream number
[5..12]  cursor       i64  big-endian, the byte offset the payload begins at
[13]     flags        u8   bit0 truncated, bit1 resync, bit2 zlib
[14]     session len  u8   bytes of session id that follow
[15..]   session      UTF-8 session id
[..]     bytes             the payload, uncompressed or deflate
```

Fourteen bytes of addressing, one byte of session length, then the terminal's
own bytes.

**Why the session id is in the header.** The original design had a 14-byte
header and no session, assuming one stream was one session. It is not: a tunnel
stream is one *machine*, and the browser and `relayclient` multiplex every shell
over it. An output frame with no session has nowhere to land, and an input frame
has no session to type into. The length byte costs one byte and keeps the
relay's rule intact.

Nothing is parsed by anyone but the two endpoints:

* The **relay** reads bytes 1–4 to find the stream, rewrites it for the other
  leg (it already translates stream numbers: `allocStream`), and forwards the
  rest untouched.
* The **member** turns a hub `protocol.Msg` into the header and back: output
  becomes binary, input becomes the message the hub already handles.
* The **client** appends the bytes to its terminal at `cursor`, which is the
  same contract as an `output` frame minus the JSON.

## Compatibility: `min(version)`, decided per stream

**A stream is v2 only when both ends of that stream speak v2.** The relay is the
only party that knows both, and it already sits between them.

1. **Member → relay.** `agent.hello` carries `v`. The relay records `member.v`.
2. **Client → relay.** The `auth` frame carries `v`. The relay records
   `client.v`; a client that authenticates by header has no frame to say it in
   and is v1, which is what those clients are.
3. **Open.** The relay computes `v = min(member.v, client.v)` and:
   * sends `open{stream, v}` to the member,
   * sends `accept{stream, v}` to the client.
4. Each side then sends `data` for that stream in the agreed form. A stream with
   `v:1` is exactly today's JSON frame — not a degraded approximation of it.

| member | client | stream | what happens |
|---|---|---|---|
| v1 | v1 | v1 | today, unchanged |
| v2 | v1 | **v1** | the v2 member sends JSON for this stream |
| v1 | v2 | **v1** | same, from the other side |
| v2 | v2 | **v2** | binary data channel |

No errors, no refusals, no "this machine needs a newer app". A mixed fleet keeps
working, and it gets faster as it upgrades.

**Upgrade order.** A new relay accepts a member's hello at any version and caps
it at its own; a new agent that meets a relay predating the version field
(the only relay that refuses a hello) drops to v1 for good and reconnects.
So relay-first is still the smooth path, and daemon-first is not a dead
machine. The agent's fallback is covered by
`TestTheAgentFallsBackToV1ForAnOldRelay`.

## The measurement

Reproduce with a 16 KiB `output` frame filled with `a`–`z`:

```go
inner := protocol.Msg{T: protocol.STOutput, SessionID: "s2", Cursor: 1234567, Data: data}
innerJSON, _ := json.Marshal(inner)                                   // 21906
v1, _ := json.Marshal(tunnel.Frame{T: tunnel.TData, Stream: 7, Payload: innerJSON})  // 29291
v2, _ := tunnel.EncodeData(7, "s2", 1234567, 0, data)                 // 16413
```

The acceptance scripts are not throughput tests and will not notice a
regression; the ratio test and these numbers are the guard.

## Test plan, and where each part lives

1. **Unit** — header round-trip, flags, a cursor past `2^32`, an overlong
   session, malformed frames: `internal/tunnel/dataframe_test.go`.
2. **Framing at the member** — output becomes binary on v2, stays JSON on v1,
   everything else stays JSON, input decodes back with its session and `z` flag:
   `internal/agent/framing_internal_test.go`.
3. **Mixed fleet** — the four cases above, asserting the version on open and
   accept, plus a binary frame crossing the relay with its payload and flags
   intact and only the stream rewritten: `internal/relay/binary_internal_test.go`.
4. **Size** — fails if v2 framing grows past 1.05× of the bytes it carries:
   `TestBinaryFramingStaysWithinFivePercent`.
5. **End to end** — `acceptance:relay` (a v1 Node client, the old behaviour) and
   `acceptance:relay-browser` (a v2 browser through a real relay to a real
   member: create, attach, input, output, replay, takeover) both pass unchanged.
