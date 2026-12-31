import assert from 'node:assert/strict'
import { test } from 'node:test'
import xterm from '@xterm/xterm'
import { linksAt } from './src/links.ts'

async function print(t, text, cols = 16) {
  const term = new xterm.Terminal({ cols, rows: 6, allowProposedApi: true })
  t.after(() => term.dispose())
  await new Promise(resolve => term.write(text, resolve))
  return term
}

test('the whole target is clickable from any wrapped row, including scrollback', async t => {
  const url = 'https://example.test/a(b)?q=' + 'x'.repeat(4600) + '&next=%2F#ok'
  const term = await print(t, `打开 (${url})。`)
  for (const y of [1, 120, term.buffer.active.length]) {
    const [link] = linksAt(term, y)
    assert.equal(link.text, url)
    assert.deepEqual(link.range.start, { x: 7, y: 1 })
    assert.deepEqual(link.range.end, { x: (5 + url.length) % term.cols + 1, y: Math.ceil((6 + url.length) / term.cols) })
  }
})

test('resizing completed output keeps the full target and wrapped coordinates', async t => {
  const url = 'https://example.test/path?q=' + 'a'.repeat(250) + '#end'
  const term = await print(t, url + '\r\n', 32)
  term.resize(23, 6)
  for (const y of [1, 7, Math.ceil(url.length / term.cols)]) {
    assert.equal(linksAt(term, y)[0].text, url)
  }
  term.resize(80, 6)
  assert.equal(linksAt(term, 2)[0].text, url)
})

test('exhausted scan budget never opens a truncated target', async t => {
  const term = await print(t, 'https://example.test/' + 'a'.repeat(70000), 128)
  assert.deepEqual(linksAt(term, 1), [])
  assert.deepEqual(linksAt(term, 300), [])
})

test('line breaks and printed spaces do not join adjacent tokens', async t => {
  const term = await print(t, 'http://localhost\r\n/path\r\nhttp://host/abc xyz')
  assert.equal(linksAt(term, 1)[0].text, 'http://localhost')
  assert.deepEqual(linksAt(term, 2), [])
  assert.equal(linksAt(term, 3)[0].text, 'http://host/abc')
  assert.deepEqual(linksAt(term, 4), [])
})

test('wide glyph at a wrap boundary and multiple links use terminal columns', async t => {
  const term = await print(t, 'http://host/abc文。 https://[::1]:8080/q#f')
  const [first, second] = linksAt(term, 2)
  assert.equal(first.text, 'http://host/abc文')
  assert.deepEqual(first.range.end, { x: 2, y: 2 })
  assert.equal(second.text, 'https://[::1]:8080/q#f')
  assert.deepEqual(second.range.start, { x: 6, y: 2 })
})
