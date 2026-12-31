import type { ILink, Terminal } from '@xterm/xterm'

const httpURL = /https?:\/\/[^\s"'<>`\\\x00-\x1f\x7f，。；：！？、（）【】《》「」『』]+/gi

function trimURL(raw: string): string {
  const pairs = new Map([[')', '('], [']', '['], ['}', '{']])
  const depth = new Map<string, number>()
  for (let i = 0; i < raw.length; i++) {
    const c = raw[i]
    if ('([{'.includes(c)) depth.set(c, (depth.get(c) ?? 0) + 1)
    const open = pairs.get(c)
    if (!open) continue
    if (!depth.get(open)) return raw.slice(0, i).replace(/[.,;:!?]+$/, '')
    depth.set(open, depth.get(open)! - 1)
  }
  return raw.replace(/[.,;:!?]+$/, '')
}

export function linksAt(term: Terminal, y: number): ILink[] {
  const buffer = term.buffer.active
  let first = y - 1
  let last = first
  // Never make a partial URL clickable if a runaway print exhausts the scan budget.
  const maxRows = Math.ceil(65536 / term.cols)
  while (first > 0 && buffer.getLine(first)?.isWrapped) {
    if (last - --first >= maxRows) return []
  }
  while (buffer.getLine(last + 1)?.isWrapped) {
    if (++last - first >= maxRows) return []
  }

  let line = ''
  const cells: number[] = []
  const cell = buffer.getNullCell()
  for (let row = first; row <= last; row++) {
    const part = buffer.getLine(row)!
    for (let x = 0; x < term.cols; x++) {
      if (!part.getCell(x, cell) || !cell.getWidth()) continue
      const chars = cell.getChars()
      // xterm leaves the last cell empty when a wide glyph starts the next row.
      if (!chars && x === term.cols - 1 && row < last && buffer.getLine(row + 1)?.getCell(0)?.getWidth() === 2) continue
      const text = chars || ' '
      for (let i = 0; i < text.length; i++) cells.push(row * term.cols + x)
      line += text
    }
  }

  const links: ILink[] = []
  for (const match of line.matchAll(httpURL)) {
    const text = trimURL(match[0])
    if (!URL.canParse(text)) continue
    const start = cells[match.index!]
    const end = cells[match.index! + text.length - 1]
    const endRow = Math.floor(end / term.cols)
    if (start >= y * term.cols || endRow < y - 1) continue
    const width = buffer.getLine(endRow)!.getCell(end % term.cols)!.getWidth()
    links.push({
      text,
      range: {
        start: { x: start % term.cols + 1, y: Math.floor(start / term.cols) + 1 },
        end: { x: end % term.cols + width, y: endRow + 1 },
      },
      hover() { if (term.element) term.element.title = text },
      leave() { term.element?.removeAttribute('title') },
      activate() { window.open(text, '_blank', 'noopener,noreferrer') },
    })
  }
  return links
}
