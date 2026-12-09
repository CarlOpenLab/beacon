// The relay's envelope, mirrored from internal/tunnel/frame.go.
//
// The relay never looks inside the payload: it routes bytes between one client
// stream and one member stream. Everything the session protocol says travels
// untouched, which is why adding session features never requires a relay
// release.

/** Tunnel frame types. */
export const TF = {
  auth: 'auth',
  authOK: 'auth.ok',
  machines: 'machines',
  open: 'open',
  accept: 'accept',
  data: 'data',
  close: 'close',
  error: 'error',
} as const

export interface TunnelMachine {
  id: string
  name: string
  online: boolean
  hostname?: string
  platform?: string
  arch?: string
  version?: number
}

export interface TunnelFrame {
  t: string
  /** Tunnel protocol version, on auth, open, accept and welcome. */
  v?: number
  /** Client-side stream id, allocated by the client. */
  stream?: number
  /** Target machine, only on `open`. */
  machine?: string
  /** Base64 of an inner session frame. */
  payload?: string
  machines?: TunnelMachine[]
  token?: string
  code?: string
  message?: string
}

// ------------------------------------------------------- v2 data channel
//
// Mirror of internal/tunnel/dataframe.go. A stream that agreed version 2 puts
// a terminal's output on a binary message: a fixed header and the bytes
// themselves, with neither JSON nor base64 around them. Everything else stays
// a JSON frame, because the stream still carries attach, role and list frames.

/** The only kind a binary data message carries today. */
export const DATA_KIND = 1

/** Data flags, one bit each. */
export const DATA_FLAG = {
  truncated: 1,
  resync: 2,
  zlib: 4,
} as const

const DATA_HEADER_FIXED = 15
const encoder = new TextEncoder()
const decoder = new TextDecoder()

export interface DecodedData {
  stream: number
  sessionId: string
  cursor: number
  flags: number
  bytes: Uint8Array
}

/** Encode one binary data message. */
export function encodeDataFrame(
  stream: number,
  sessionId: string,
  cursor: number,
  flags: number,
  bytes: Uint8Array,
): ArrayBuffer | null {
  const sid = encoder.encode(sessionId)
  if (sid.length > 255) return null
  const buf = new Uint8Array(DATA_HEADER_FIXED + sid.length + bytes.length)
  const view = new DataView(buf.buffer)
  view.setUint8(0, DATA_KIND)
  view.setUint32(1, stream)
  view.setBigInt64(5, BigInt(Math.trunc(cursor)))
  view.setUint8(13, flags)
  view.setUint8(14, sid.length)
  buf.set(sid, DATA_HEADER_FIXED)
  buf.set(bytes, DATA_HEADER_FIXED + sid.length)
  return buf.buffer
}

/** Decode a binary data message, or return null for anything else. */
export function decodeDataFrame(buf: ArrayBuffer): DecodedData | null {
  if (buf.byteLength < DATA_HEADER_FIXED) return null
  const view = new DataView(buf)
  if (view.getUint8(0) !== DATA_KIND) return null
  const n = view.getUint8(14)
  if (buf.byteLength < DATA_HEADER_FIXED + n) return null
  const bytes = new Uint8Array(buf)
  return {
    stream: view.getUint32(1),
    cursor: Number(view.getBigInt64(5)),
    flags: view.getUint8(13),
    sessionId: decoder.decode(bytes.subarray(DATA_HEADER_FIXED, DATA_HEADER_FIXED + n)),
    bytes: bytes.subarray(DATA_HEADER_FIXED + n),
  }
}

/** The relay's own error codes we react to by name. */
export const TFERR = {
  unauthorized: 'unauthorized',
  machineOffline: 'machine_offline',
  streamLimit: 'stream_limit',
} as const

// ------------------------------------------------------------------ base64

/**
 * Base64 for the tunnel payload.
 *
 * The inner session frame is JSON containing base64 PTY bytes, so the payload
 * is JSON over JSON. It stays a string on the wire so a member can forward a
 * frame without decoding it.
 */
export function toBase64(text: string): string {
  const bytes = new TextEncoder().encode(text)
  let bin = ''
  // Chunked, not byte-at-a-time: string concatenation is quadratic in the
  // number of appends, and a pasted block rides through here on its way to the
  // relay — one `+=` per byte turns a 64 KB paste into seconds of jank.
  const CHUNK = 0x8000
  for (let i = 0; i < bytes.length; i += CHUNK) {
    bin += String.fromCharCode(...bytes.subarray(i, i + CHUNK))
  }
  return btoa(bin)
}

export function fromBase64(b64: string): string {
  const bin = atob(b64)
  const bytes = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i)
  return new TextDecoder().decode(bytes)
}