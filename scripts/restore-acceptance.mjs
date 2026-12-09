// The restore acceptance: a daemon that comes up after a restart must offer the
// shells the last one had, and taking one of those offers must turn the row back
// into a live shell under the same id.
//
// This runs the real binary twice — write, restart, list, reopen — because the
// three places this feature can break are all wiring: the path a binary hands
// the hub, the file the hub reads at start, and the id a client sends back. Node
// 24 ships fetch and WebSocket, so this needs no dependency.
//
//   node scripts/restore-acceptance.mjs

import { spawn } from 'node:child_process'
import { existsSync } from 'node:fs'
import { mkdtemp, writeFile, readFile, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'

// Windows builds carry an extension and Node refuses to append one, so the
// binary is named as it is on disk rather than as it is written in the docs.
const TFD = resolve(process.env.TFD ?? (existsSync('bin/tfd.exe') ? 'bin/tfd.exe' : 'bin/tfd'))

const TOKEN = 'restore-acceptance-token'
const configHome = await mkdtemp(join(tmpdir(), 'beacon-restore-'))
const sessionsFile = join(configHome, 'sessions.json')

let failures = 0
const check = (ok, what, detail = '') => {
  if (ok) {
    console.log(`  ok   ${what}`)
    return
  }
  failures++
  console.log(`  FAIL ${what}${detail ? ` — ${detail}` : ''}`)
}

function fail(message) {
  console.error(message)
  cleanup(1)
}

function cleanup(code) {
  if (tfd && !tfd.killed) tfd.kill()
  rm(configHome, { recursive: true, force: true }).finally(() => process.exit(code))
}

// startTfd runs the daemon against this config home and resolves once it has
// printed the address it bound.
function startTfd() {
  return new Promise((resolve, reject) => {
    const child = spawn(TFD, ['-addr', '127.0.0.1:0', '-token', TOKEN], {
      env: { ...process.env, BEACON_CONFIG_HOME: configHome },
      stdio: ['ignore', 'pipe', 'pipe'],
    })
    let out = ''
    const onData = (chunk) => {
      out += chunk.toString()
      const m = out.match(/listening on (127\.0\.0\.1:\d+)/)
      if (m) resolve({ child, addr: m[1] })
    }
    child.stdout.on('data', onData)
    child.stderr.on('data', onData)
    child.on('exit', (code) => reject(new Error(`tfd exited early (${code}):\n${out}`)))
  })
}

// client opens one socket and gives back a request/response pair.
async function client(addr) {
  const ws = new WebSocket(`ws://${addr}/ws?token=${TOKEN}`)
  const inbox = []
  const waiters = []
  ws.addEventListener('message', (ev) => {
    const msg = JSON.parse(ev.data)
    const i = waiters.findIndex((w) => w.match(msg))
    if (i >= 0) waiters.splice(i, 1)[0].resolve(msg)
    else inbox.push(msg)
  })
  await new Promise((resolve, reject) => {
    ws.addEventListener('open', resolve, { once: true })
    ws.addEventListener('error', () => reject(new Error('websocket refused')), { once: true })
  })
  const send = (msg) => ws.send(JSON.stringify(msg))
  const wait = (match, what, ms = 8000) =>
    new Promise((resolve, reject) => {
      const i = inbox.findIndex(match)
      if (i >= 0) return resolve(inbox.splice(i, 1)[0])
      const timer = setTimeout(() => reject(new Error(`timed out waiting for ${what}`)), ms)
      waiters.push({ match, resolve: (m) => { clearTimeout(timer); resolve(m) } })
    })
  send({ t: 'hello', v: 2 })
  await wait((m) => m.t === 'hello', 'the handshake')
  return { ws, send, wait }
}

let tfd
try {
  const work = join(configHome, 'work')
  await mkdirp(work)

  // The manifest the previous run would have left: one shell, in a directory
  // that exists, under an id the reopen has to come back to.
  const now = new Date().toISOString()
  await writeFile(sessionsFile, JSON.stringify({
    version: 1,
    records: [{
      id: 'restored-one',
      cwd: work,
      shell: '',
      title: 'the shell before the restart',
      cols: 120,
      rows: 40,
      createdAt: now,
      seenAt: now,
    }],
  }, null, 2))

  console.log('\nafter a restart')
  const first = await startTfd()
  tfd = first.child
  const c1 = await client(first.addr)
  c1.send({ t: 'list' })
  const listed = await c1.wait((m) => m.t === 'sessions', 'the session list')
  const rows = listed.sessions || []
  check(rows.length === 1, 'the shell the machine had is still listed', `${rows.length} rows`)
  const row = rows[0] || {}
  check(row.recoverable === true, 'the row says it is recoverable')
  check(row.alive === false, 'the row does not claim a running process')
  check(row.sessionId === 'restored-one', 'the row keeps its id', row.sessionId)
  check(row.cwd === work, 'the row remembers its directory', row.cwd)
  check(row.title === 'the shell before the restart', 'the row remembers its name', row.title)
  check(row.cols === 120 && row.rows === 40, 'the row remembers its rectangle', `${row.cols}x${row.rows}`)

  console.log('\nreopening it')
  // The client reopens the offer the way the protocol allows: create, under the
  // id the row carried, in the directory it remembered.
  c1.send({ t: 'create', sessionId: 'restored-one', cols: 120, rows: 40, cwd: work })
  const created = await c1.wait((m) => m.t === 'created' || m.t === 'error', 'the create answer')
  check(created.t === 'created', 'the shell came back', created.code || '')
  check(created.sessionId === 'restored-one', 'it came back under its own id', created.sessionId)
  c1.send({ t: 'list' })
  const after = await c1.wait((m) => m.t === 'sessions', 'the session list')
  const live = (after.sessions || []).find((s) => s.sessionId === 'restored-one') || {}
  check(live.alive === true, 'the row is a live shell again')
  check(live.recoverable !== true, 'the live row is not also offered back')
  check((after.sessions || []).length === 1, 'one shell, one row', `${(after.sessions || []).length} rows`)

  console.log('\nafter a clean stop')
  c1.ws.close()
  await stop(tfd)
  tfd = null
  const kept = JSON.parse(await readFile(sessionsFile, 'utf8'))
  check(kept.records.some((r) => r.id === 'restored-one'), 'the shell is written down for the next start')

  console.log('\nand after starting again')
  // The shell the stop took with it: a live session was running when the daemon
  // ended, so the next start must offer it back — that is the whole promise.
  const second = await startTfd()
  tfd = second.child
  const c2 = await client(second.addr)
  c2.send({ t: 'list' })
  const again = await c2.wait((m) => m.t === 'sessions', 'the session list')
  const rows2 = again.sessions || []
  check(rows2.length === 1, 'one shell, one row after the restart', `${rows2.length} rows`)
  const back = rows2[0] || {}
  check(back.sessionId === 'restored-one', 'the shell keeps its id across the restart', back.sessionId)
  check(back.recoverable === true, 'the shell the stop took with it is offered back')
  check(back.alive === false, 'and is not claimed to be running')
  check(back.cwd === work, 'it comes back in the directory it was in', back.cwd)
} catch (err) {
  fail(`\nacceptance failed: ${err.stack || err}`)
}

cleanup(failures === 0 ? 0 : 1)

// --- helpers ---

async function mkdirp(dir) {
  const { mkdir } = await import('node:fs/promises')
  await mkdir(dir, { recursive: true })
}

// stop ends the daemon and waits for it, so the manifest it writes on the way
// out is the one the next assertion reads.
function stop(child) {
  return new Promise((resolve) => {
    child.on('exit', resolve)
    child.kill()
  })
}
