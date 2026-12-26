// Reads MKV and WebM as one stream from any moment, giving out each picture and sound as soon as it arrives.
type Part = {track: number, time: number, key: boolean, data: Uint8Array, lasts: number}
type Strand = {number: number, type: number, step: number, strip: Uint8Array, plain: boolean, zip: boolean, codec: string, about: Uint8Array}

/** Bytes of a file from one place on, taken no faster than they are used. */
class Bytes {
  private parts: Uint8Array[] = []; private have = 0; private from?: ReadableStreamDefaultReader<Uint8Array>; private end = false; private size = 0; private stop = new AbortController()
  constructor(private url: string, public at: number) {}
  private busy?: Promise<boolean>
  /** Gets the next bytes. Two readers at once, such as preparing and playing, share one download. */
  private more() { return this.busy ??= this.load().finally(() => { this.busy = undefined }) }
  private async load() {
    for (let tries = 0; ;) try {
      if (!this.from) {
        const start = this.at + this.have, r = await fetch(this.url, {headers: {Range: `bytes=${start}-`}, signal: this.stop.signal, cache: "no-store"})   // from its cache, a browser may give half of an earlier, stopped download
        if (r.status === 416) { this.end = true; return false }
        if (r.status !== 206 && !(r.status === 200 && !start)) throw Error("HTTP " + r.status)
        this.size = start + Number(r.headers.get("Content-Length") ?? 0)
        this.from = r.body!.getReader()
      }
      const {done, value} = await this.from.read()
      if (done && this.at + this.have < this.size) throw Error("cut off")
      if (done) { this.end = true; return false }
      this.parts.push(value); this.have += value.length
      return true
    } catch (e) {
      this.from = undefined
      if (this.stop.signal.aborted || ++tries > 3) throw e
      await new Promise(ok => setTimeout(ok, 400 * tries))
    }
  }
  private kept: Uint8Array[] | null = []
  /** All bytes taken so far, which is asked for once. */
  past() { const all = new Uint8Array(this.at); let at = 0; for (const p of this.kept!) { all.set(p, at); at += p.length } this.kept = null; return all }
  /** Looks at the next bytes without taking them. Fewer at the end of the file. */
  async see(n: number) {
    while (this.have < n && !this.end && await this.more());
    if (this.parts.length > 1 && this.parts[0].length < n) {
      let k = 0, sum = 0; while (k < this.parts.length && sum < n) sum += this.parts[k++].length
      const one = new Uint8Array(sum); let at = 0; for (const p of this.parts.splice(0, k)) { one.set(p, at); at += p.length }
      this.parts.unshift(one)
    }
    return (this.parts[0] ?? new Uint8Array()).subarray(0, n)
  }
  async take(n: number) { const got = await this.see(n); if (got.length < n) throw Error("the file ends too early"); this.drop(n); return got }
  private drop(n: number) {
    this.at += n; this.have -= n
    while (n) { const p = this.parts[0]; this.kept?.push(p.subarray(0, n)); if (p.length > n) { this.parts[0] = p.subarray(n); break } n -= p.length; this.parts.shift() }
  }
  async skip(n: number) {
    while (n > this.have) {
      if (this.busy) { await this.busy; continue }
      if (n - this.have > 4e6) { this.kept?.push(new Uint8Array(n)); this.at += n; this.parts = []; this.have = 0; this.from?.cancel().catch(() => {}); this.from = undefined; return }
      if (this.have) { n -= this.have; this.drop(this.have) }
      if (!await this.more()) return
    }
    this.drop(n)
  }
  close() { this.stop.abort(); this.parts = [] }
}

const MK = {segment: 0x18538067, seek: 0x114d9b74, info: 0x1549a966, tracks: 0x1654ae6b, cues: 0x1c53bb6b, cluster: 0x1f43b675, group: 0xa0, simple: 0xa3, block: 0xa1, time: 0xe7, files: 0x1941a469}
const whole = (b: Uint8Array) => b.reduce((n, x) => n * 256 + x, 0)
function vint(b: Uint8Array, at: number, keep: boolean): [number, number] {   // value and length; Infinity means "not said"
  const n = Math.clz32(b[at]) - 23
  if (n > 8 || at + n > b.length) return [NaN, 1]
  let v = keep ? b[at] : b[at] & (0xff >> n), all = v === 0xff >> n
  for (let i = 1; i < n; i++) { v = v * 256 + b[at + i]; all &&= b[at + i] === 255 }
  return [all && !keep ? Infinity : v, n]
}
function* elements(b: Uint8Array): Generator<[number, Uint8Array]> {
  for (let at = 0; at < b.length;) {
    const [id, a] = vint(b, at, true), [size, c] = vint(b, at + a, false), from = at + a + c
    if (Number.isNaN(id) || Number.isNaN(size)) return
    yield [id, b.subarray(from, from + size)]; at = from + size
  }
}
const child = (b: Uint8Array | undefined, ...path: number[]) => path.reduce<Uint8Array | undefined>((at, id) => { if (at) for (const [i, v] of elements(at)) if (i === id) return v; return undefined }, b)
const float = (b: Uint8Array) => { const v = new DataView(b.buffer, b.byteOffset, b.length); return b.length === 4 ? v.getFloat32(0) : v.getFloat64(0) }

class MKV {
  tracks: Strand[] = []; length = 0; private tick = .001; private base = 0; private body = 0; private cues: {time: number, at: number}[] = []; private cuesAt = 0; private filesAt = 0
  private first?: Bytes   // still at the first cluster, for starting at the beginning
  private start = new Uint8Array()   // everything before it
  constructor(private url: string) {}
  /** Reads up to the first picture, or gives false for another kind of file. */
  async open() {
    const file = this.first = new Bytes(this.url, 0)
    if (whole((await file.see(4))) !== 0x1a45dfa3) { file.close(); return false }
    for (;;) {
      const [id, size, head] = await this.next(file)
      if (id === MK.files) this.filesAt = file.at
      if (id === MK.segment) { await file.take(head); this.base = file.at; continue }
      if (id === MK.cluster) { this.body = file.at; this.start = file.past(); break }
      if (id === MK.info || id === MK.tracks || id === MK.seek || id === MK.cues) { await file.take(head); this.learn(id, await file.take(size)) } else await file.skip(head + size)
    }
    if (!this.tracks.length || !this.length) throw Error("no track list")
    return true
  }
  /** The file up to its first cluster, as if it ended there. The formats are all in that part. */
  get before() { return this.start.length }
  head(a: number, b: number) { return this.start.slice(a, b) }
  close() { this.first?.close() }
  private async next(file: Bytes) { const b = await file.see(12), [id, a] = vint(b, 0, true), [size, c] = vint(b, a, false); if (Number.isNaN(id) || Number.isNaN(size)) throw Error("not a video file"); return [id, size, a + c] }
  private learn(id: number, b: Uint8Array) {
    if (id === MK.info) { this.tick = whole(child(b, 0x2ad7b1) ?? new Uint8Array([15, 66, 64])) / 1e9; const d = child(b, 0x4489); if (d) this.length = float(d) * this.tick }
    if (id === MK.seek) for (const [i, s] of elements(b)) if (i === 0x4dbb && whole(child(s, 0x53ab) ?? new Uint8Array()) === MK.cues) this.cuesAt = whole(child(s, 0x53ac)!); else if (i === 0x4dbb && whole(child(s, 0x53ab) ?? new Uint8Array()) === MK.files) this.filesAt = this.base + whole(child(s, 0x53ac)!)
    if (id === MK.cues) for (const [i, p] of elements(b)) if (i === 0xbb) for (const [j, t] of elements(p)) if (j === 0xb7 && whole(child(t, 0xf7)!) === this.tracks.find(t => t.type === 1)?.number) this.cues.push({time: whole(child(p, 0xb3)!) * this.tick, at: whole(child(t, 0xf1)!)})
    if (id === MK.tracks) for (const [i, t] of elements(b)) if (i === 0xae) {
      const packed = child(t, 0x6d80, 0x6240, 0x5034), how = packed && whole(child(packed, 0x4254) ?? new Uint8Array([0]))   // 3: the same first bytes left out of every block
      this.tracks.push({number: whole(child(t, 0xd7)!), type: whole(child(t, 0x83)!), step: whole(child(t, 0x23e383) ?? new Uint8Array()) / 1e9, strip: how === 3 ? child(packed, 0x4255)!.slice() : new Uint8Array(), plain: !child(t, 0x6d80) || how === 3,
        zip: how === 0, codec: new TextDecoder().decode(child(t, 0x86) ?? new Uint8Array()), about: (child(t, 0x63a2) ?? new Uint8Array()).slice()})
    }
  }
  private async index() {
    if (this.cues.length || !this.cuesAt) return
    const file = new Bytes(this.url, this.base + this.cuesAt)
    try { const [id, size, head] = await this.next(file); if (id === MK.cues) { await file.take(head); this.learn(id, await file.take(size)) } } finally { file.close() }
    this.cues.sort((a, b) => a.time - b.time)
  }
  /** Where the last whole picture before a moment is, and the bytes from there. */
  async from(at: number) {
    if (at > 0) await this.index()
    const cue = this.cues.findLast(c => c.time <= at + .001)
    if (at > 15 && !cue) throw Error("no index")   // looking for the place would take longer than converting
    const place = cue ? this.base + cue.at : this.body, first = this.first
    this.first = undefined
    if (first?.at === place) return first
    first?.close()
    return new Bytes(this.url, place)
  }
  /** The fonts that came with the film, for its subtitles. */
  async fonts() {
    if (!this.filesAt) return []
    const file = new Bytes(this.url, this.filesAt)
    try {
      const [id, size, head] = await this.next(file)
      if (id !== MK.files || size > 60e6) return []
      await file.take(head)
      return [...elements(await file.take(size))].filter(([i, f]) => i === 0x61a7 && /font|ttf|otf|octet/i.test(new TextDecoder().decode(child(f, 0x4660) ?? new Uint8Array()))).map(([, f]) => child(f, 0x465c)!.slice())
    } finally { file.close() }
  }
  async* blocks(file: Bytes, wanted: number[]): AsyncGenerator<Part> {
    const know = new Map(this.tracks.map(t => [t.number, t]))
    let time = 0
    for (;;) {
      if (!(await file.see(1)).length) return
      const [id, size, head] = await this.next(file)
      if (id === MK.cluster) { await file.take(head); continue }
      if (id === MK.time) { await file.take(head); time = whole(await file.take(size)); continue }
      if (id !== MK.simple && id !== MK.group) { await file.skip(head + size); continue }
      const start = await file.see(head + Math.min(size, 24)), group = id === MK.group
      if (!group && !wanted.includes(vint(start, head, false)[0])) { await file.skip(head + size); continue }
      await file.take(head)
      const all = await file.take(size), b = group ? child(all, MK.block)! : all, [track, n] = vint(b, 0, false), t = know.get(track)
      if (!t || !wanted.includes(track)) continue
      const flags = b[n + 2], key = group ? !child(all, 0xfb) : !!(flags & 0x80), lasts = group ? whole(child(all, 0x9b) ?? new Uint8Array()) * this.tick : 0, when = (time + ((b[n] << 8 | b[n + 1]) << 16 >> 16)) * this.tick
      let i = 0
      for (const data of unlace(b.subarray(n + 3), flags >> 1 & 3)) {
        const full = t.strip.length ? new Uint8Array(t.strip.length + data.length) : data
        if (t.strip.length) { full.set(t.strip); full.set(data, t.strip.length) }
        yield {track, time: when + i++ * t.step, key, data: full, lasts}
      }
    }
  }
}
// Several sounds can share one block. Their sizes come first, written in one of three ways.
function* unlace(b: Uint8Array, how: number): Generator<Uint8Array> {
  if (!how) return yield b
  const count = b[0] + 1, sizes: number[] = []
  let at = 1
  if (how === 2) for (let i = 1; i < count; i++) sizes.push((b.length - 1) / count)
  else if (how === 1) for (let i = 1; i < count; i++) { let s = 0; do s += b[at]; while (b[at++] === 255); sizes.push(s) }
  else for (let i = 1; i < count; i++) { const [v, n] = vint(b, at, false); at += n; sizes.push(i > 1 ? sizes[i - 2] + v - (2 ** (7 * n - 1) - 1) : v) }
  for (const s of sizes) { yield b.subarray(at, at + s); at += s }
  yield b.subarray(at)
}
// ---------- subtitles inside the film
const unzip = async (b: Uint8Array) => new Uint8Array(await new Response(new Blob([b as BlobPart]).stream().pipeThrough(new DecompressionStream("deflate"))).arrayBuffer())
const assTime = (s: number) => { const n = Math.max(0, Math.round(s * 100)); return `${Math.floor(n / 360000)}:${String(Math.floor(n / 6000) % 60).padStart(2, "0")}:${String(Math.floor(n / 100) % 60).padStart(2, "0")}.${String(n % 100).padStart(2, "0")}` }
const PLAIN_ASS = `[Script Info]
ScriptType: v4.00+
PlayResX: 384
PlayResY: 288
ScaledBorderAndShadow: yes

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Default,Arial,16,&Hffffff,&Hffffff,&H0,&H0,0,0,0,0,100,100,0,0,1,1,0,2,10,10,10,1
`
/** Takes tags out until none is left: taking one out can put the halves of another together. */
function untagged(text: string) {
  for (let before = ""; before !== text;) { before = text; text = text.replace(/<\/?[a-z][^<>]*>/gi, "") }
  return text
}

/** Writes the lines of one subtitle track as an ASS file, or gives null for a kind that isn't text. */
function linesOf({codec, about}: Pick<Strand, "codec" | "about">) {
  const styled = /^S_TEXT\/(ASS|SSA)$/.test(codec)
  if (!styled && codec !== "S_TEXT/UTF8") return null
  const head = (styled ? new TextDecoder().decode(about).replace(/\0/g, "").split(/^\[Events\]/im)[0] : PLAIN_ASS) + "\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"
  const lines = new Set<string>()
  return {
    text: () => head + [...lines].join(""),
    /** True when this one is new: after a skip back the same lines come by again. */
    add(data: Uint8Array, at: number, lasts: number) {
      const said = new TextDecoder().decode(data).replace(/\0+$/, ""), when = `${assTime(at)},${assTime(at + (lasts || 5))}`
      const [, layer = "0", rest = ""] = said.match(/^[^,]*,([^,]*),([^]*)$/) ?? []   // which line of the original file, its layer, and everything after the times
      const text = styled ? rest.replace(/\r?\n/g, "\\N") : "Default,,0,0,0,," + untagged(said.trim().replace(/<(\/?)([biu])>/gi, (_, off, tag) => `{\\${tag.toLowerCase()}${off ? 0 : 1}}`)).replace(/\r?\n/g, "\\N")
      const line = `Dialogue: ${styled ? parseInt(layer) || 0 : 0},${when},${text}\n`, before = lines.size
      lines.add(line)
      return lines.size > before
    },
  }
}
