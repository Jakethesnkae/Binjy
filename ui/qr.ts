// A QR code for an address, so someone in front of a TV can go on with their phone. Follows ISO 18004: bytes, the lowest correction, versions 1 to 10.
const QR_SIZES = [[19, 7, 1], [34, 10, 1], [55, 15, 1], [80, 20, 1], [108, 26, 1], [136, 18, 2], [156, 20, 2], [194, 24, 2], [232, 30, 2], [274, 18, 4]]   // bytes for the text, for correction per block, and blocks
const QR_MARKS = [[], [6, 18], [6, 22], [6, 26], [6, 30], [6, 34], [6, 22, 38], [6, 24, 42], [6, 26, 46], [6, 28, 50]]
function qrSquares(text: string): boolean[][] {
  const bytes = [...new TextEncoder().encode(text)], at = QR_SIZES.findIndex(([room], v) => bytes.length + (v < 9 ? 2 : 3) <= room)
  if (at < 0) throw Error("too long for a QR code")
  const [room, extra, blocks] = QR_SIZES[at], version = at + 1, size = version * 4 + 17
  // The text, with its length before it, filled up to the size
  const bits: number[] = [], put = (n: number, many: number) => { for (let i = many - 1; i >= 0; i--) bits.push(n >> i & 1) }
  put(4, 4); put(bytes.length, version < 10 ? 8 : 16); for (const b of bytes) put(b, 8)
  put(0, Math.min(4, room * 8 - bits.length)); while (bits.length % 8) bits.push(0)
  const data: number[] = []; for (let i = 0; i < bits.length; i += 8) data.push(parseInt(bits.slice(i, i + 8).join(""), 2))
  for (let i = 0; data.length < room; i++) data.push(i % 2 ? 17 : 236)
  // Correction, in the field of 256
  const power: number[] = [], log: number[] = []; for (let i = 0, x = 1; i < 255; i++) { power[i] = x; log[x] = i; x <<= 1; if (x > 255) x ^= 285 }
  const times = (a: number, b: number) => a && b ? power[(log[a] + log[b]) % 255] : 0
  let by = [1]; for (let i = 0; i < extra; i++) by = [...by, 0].map((v, k) => v ^ (k ? times(by[k - 1], power[i]) : 0))
  const parts: number[][] = [], fixes: number[][] = []
  for (let b = 0, from = 0; b < blocks; b++) {
    const long = Math.floor(room / blocks) + Number(b >= blocks - room % blocks), part = data.slice(from, from += long), left = [...part, ...Array(extra).fill(0)]
    for (let i = 0; i < part.length; i++) { const first = left[i]; if (first) by.forEach((v, k) => left[i + k] ^= times(v, first)) }
    parts.push(part); fixes.push(left.slice(part.length))
  }
  const mixed = [parts, fixes].flatMap(all => Array.from({length: Math.max(...all.map(p => p.length))}, (_, i) => all.flatMap(p => i < p.length ? [p[i]] : [])).flat())
  // The parts that are always the same
  const on: (boolean | undefined)[][] = Array.from({length: size}, () => Array(size)), set = (x: number, y: number, v: boolean) => { if (x >= 0 && y >= 0 && x < size && y < size) on[y][x] = v }
  for (const [cx, cy] of [[3, 3], [size - 4, 3], [3, size - 4]]) for (let y = -4; y <= 4; y++) for (let x = -4; x <= 4; x++) { const far = Math.max(Math.abs(x), Math.abs(y)); set(cx + x, cy + y, far !== 2 && far !== 4) }
  const marks = QR_MARKS[at]; for (const y of marks) for (const x of marks) if (on[y][x] === undefined) for (let j = -2; j <= 2; j++) for (let i = -2; i <= 2; i++) set(x + i, y + j, Math.max(Math.abs(i), Math.abs(j)) !== 1)
  for (let i = 8; i < size - 8; i++) { on[6][i] ??= i % 2 === 0; on[i][6] ??= i % 2 === 0 }
  const rest = (n: number, by: number, more: number) => { let r = n << more; for (let i = 31 - Math.clz32(r); i >= more; i = 31 - Math.clz32(r)) r ^= by << i - more; return n << more | r }
  // shortcut: always the first of the eight patterns. Every reader takes it; try them all if one ever has trouble.
  const says = rest(1 << 3, 0x537, 10) ^ 0x5412
  for (let i = 0; i < 15; i++) {
    const v = !!(says >> i & 1)
    i < 6 ? set(8, i, v) : i < 8 ? set(8, i + 1, v) : i === 8 ? set(7, 8, v) : set(14 - i, 8, v)
    i < 8 ? set(size - 1 - i, 8, v) : set(8, size - 15 + i, v)
  }
  set(8, size - 8, true)
  if (version > 6) { const n = rest(version, 0x1f25, 12); for (let i = 0; i < 18; i++) { const a = Math.floor(i / 3), b = size - 11 + i % 3, v = !!(n >> i & 1); set(a, b, v); set(b, a, v) } }
  // The rest goes up and down in columns of two, from the right
  let next = 0
  for (let x = size - 1, up = true; x > 0; x -= 2, up = !up) {
    if (x === 6) x--
    for (let i = 0; i < size; i++) { const y = up ? size - 1 - i : i; for (const k of [x, x - 1]) if (on[y][k] === undefined) { on[y][k] = !!(mixed[next >> 3] >> 7 - next % 8 & 1) !== ((k + y) % 2 === 0); next++ } }
  }
  return on as boolean[][]
}
function qrCode(text: string) {
  const all = qrSquares(text), size = all.length + 8, box = document.createElementNS("http://www.w3.org/2000/svg", "svg"), dark = document.createElementNS("http://www.w3.org/2000/svg", "path")
  box.setAttribute("viewBox", `0 0 ${size} ${size}`); box.setAttribute("class", "qr"); box.setAttribute("role", "img"); box.setAttribute("aria-label", "QR code")
  dark.setAttribute("d", all.flatMap((row, y) => row.flatMap((v, x) => v ? [`M${x + 4} ${y + 4}h1v1h-1z`] : [])).join("")); box.append(dark)
  return box
}
