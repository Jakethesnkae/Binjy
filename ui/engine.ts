// Plays the original file when the browser can show its picture but not open it as it is, because of its container, Dolby or
// DTS sound, or a second soundtrack. Mediabunny reads the file and decodes the sound; this hands the browser small pieces
// of it from exactly where it's needed, so playback starts before a whole piece as a server would cut it has arrived.
type Bunny = typeof import("mediabunny")
type Packet = import("mediabunny").EncodedPacket
type Sound = {codec: string, config: AudioDecoderConfig | null, same: boolean, channels: number, rate: number, lower: boolean}
type Opened = {lib: Bunny, length: number, video: {codec: string, config: VideoDecoderConfig, ours: boolean}, sound: Sound | null, close(): void, words?: Words, spare?: ReturnType<typeof asAAC>,   // a sound converter that's already running
  /** Everything from the last whole picture before a moment on, in the order of the file. */
  packets(from: number): AsyncGenerator<[kind: "video" | "audio", packet: Packet]>, ready(at: number): Promise<unknown>}
/** Subtitles found inside the film while it's being read. They grow as the reading goes on. */
type Words = {text(): string, fonts(): Promise<Uint8Array[]>, told: (() => void) | null}
type Piece = {bytes: Uint8Array<ArrayBuffer>, from: number, to: number}

const PARTS = "/lib/mediabunny-1.66.8/", Pieces = window.ManagedMediaSource ?? window.MediaSource
const ENGINE = !!Pieces?.isTypeSupported('video/mp4; codecs="avc1.640028"') && !!window.WebAssembly
const part = (name: string): Promise<{register(): void}> => import(`${PARTS}${name}.js`)
const TOO_LARGE = "too large for this browser", AHEAD = 40, BEHIND = 30   // seconds kept loaded around where you are

const fits = (kind: string, name?: string) => !!name && Pieces!.isTypeSupported(`${kind}/mp4; codecs="${name}"`)
const DECODERS: Record<string, string> = {ac3: "ac3", eac3: "ac3", dts: "dts", dca: "dts", truehd: "truehd"}

/** Teaches this browser H.265: each piece becomes H.264 in the background, on the processor. */
type Teacher = typeof import("@hevcjs/core")
let taught: {hdr: boolean, lib: Promise<Teacher>} | null = null
const CORES = Math.max(1, Math.min(4, (navigator.hardwareConcurrency || 2) >> 1))   // each takes a stretch of the film; 4K needs about 300 MB for one
const learnHEVC = (hdr: boolean) => {
  if (taught?.hdr === hdr) return taught.lib
  const lib = (import(PARTS + "h265.js") as Promise<Teacher>).then(lib => {
    lib.uninstallMSEIntercept()
    lib.installMSEIntercept({workerUrl: PARTS + "h265-1.9.3-2/worker.js" + (hdr ? "?pq" : ""), wasmUrl: PARTS + "h265-1.9.3-2/hevc-decode.js", poolSize: CORES, bitrate: 8e6})   // its own 5 Mbps look soft, and this stays on the computer
    return lib
  })
  taught = {hdr, lib}
  return lib
}
/** What kind of picture an H.265 packet starts with: 8 and 9 lean on the stretch before, 16 to 20 start a film afresh, 21 starts a stretch only. */
function kindOf(p: Packet) {
  const d = p.data
  for (let at = 0; at + 5 < d.length;) { const kind = d[at + 4] >> 1 & 63; if (kind < 32) return {kind, at: at + 4}; at += 4 + (d[at] << 24 | d[at + 1] << 16 | d[at + 2] << 8 | d[at + 3]) >>> 0 }
  return {kind: -1, at: 0}
}
/** A stretch any of the decoders can start with. In films from discs the first pictures of a stretch lean on the one before, so that comes along once more. */
function alone(lib: Bunny, list: Packet[], before: Packet[]) {
  const leans = (l: Packet[]) => l.filter((p, i) => i && p.timestamp < l[0].timestamp && [8, 9].includes(kindOf(p).kind)), loose = leans(list)
  const all = loose.length && before.length ? [...before, ...list] : list, first = all[0], {kind, at} = kindOf(first), off = new Set(all === list ? loose : leans(before))
  if (kind !== 21) return all.filter(p => !off.has(p))
  const data = first.data.slice(); data[at] = data[at] & 0x81 | 16 << 1
  return [new lib.EncodedPacket(data, "key", first.timestamp, first.duration), ...all.slice(1).filter(p => !off.has(p))]
}

/** Finds out what a file holds and loads what's needed to start at a moment. Asking early makes starting later quick. */
async function openFile(url: string, nth: number, at: number, soundCodec = "", inside?: number, hdr = false): Promise<Opened> {
  const plain = {ac3: "ac-3", eac3: "ec-3", aac: "mp4a.40.2"}[soundCodec]   // the parts for the sound come along while the file is being opened
  const parts = DECODERS[soundCodec] && !fits("audio", plain) ? Promise.all([part(DECODERS[soundCodec]), part("aac")]) : null
  parts?.catch(() => {})
  const mkv = new MKV(url), [lib, isMKV] = await Promise.all([import(PARTS + "engine.js") as Promise<Bunny>, mkv.open()])
  // Mediabunny works out the formats from the start of the file, which is already here.
  const online = () => new lib.UrlSource(url, {requestInit: {cache: "no-store"}, maxCacheSize: 48 << 20, getRetryDelay: n => n < 3 ? .5 * 2 ** n : null}), formats = [lib.MATROSKA, lib.WEBM, lib.MP4, lib.QTFF]
  let input = new lib.Input({formats, source: isMKV ? new lib.CustomSource({getSize: () => mkv.before, read: (a, b) => mkv.head(a, b)}) : online()})
  const close = () => { mkv.close(); input.dispose() }
  try {
    let picture = await input.getPrimaryVideoTrack(), config = await picture?.getDecoderConfig()
    if (!config && isMKV) { input.dispose(); input = new lib.Input({formats, source: online()}); picture = await input.getPrimaryVideoTrack(); config = await picture?.getDecoderConfig() }   // VP9 only says in its first picture
    const track = (await input.getAudioTracks())[nth], codec = await picture?.getCodec()
    // The same format has two names, and some browsers know only the first. The pieces made here are always of that kind.
    if (config && codec === "hevc") config = {...config, codec: config.codec.replace(/^hev1/, "hvc1")}
    const ours = !!config && codec === "hevc" && (!!taught || !fits("video", config.codec)) && CAN.includes("hevc-slow")
    if (ours) await learnHEVC(hdr)
    if (!config || !fits("video", config.codec)) throw Error("this browser can't show the picture")
    let sound: Sound | null = null
    if (track) {
      const codec = await track.getCodec() as string, config = await track.getDecoderConfig(), same = fits("audio", config?.codec)
      sound = {codec, config, same, channels: Math.min(6, await track.getNumberOfChannels()), rate: Math.min(48000, await track.getSampleRate()), lower: await track.getSampleRate() > 48000}
      if (!same) {
        if (!DECODERS[codec]) throw Error("no decoder for " + codec);
        const [decoder, encoder] = await (parts ?? Promise.all([part(DECODERS[codec]), part("aac")]))
        decoder.register()
        if (!await lib.canEncodeAudio("aac", {numberOfChannels: sound.channels, sampleRate: sound.rate})) encoder.register()
      }
    }
    const file = {lib, video: {codec: codec!, config, ours}, sound, close: () => { close(); spare?.then(s => s.close()).catch(() => {}) }, spare: undefined as Opened["spare"]}
    const spare = file.spare = sound && !sound.same ? asAAC(file) : undefined
    spare?.catch(() => {})
    if (isMKV) {
      const [v, a] = [1, 2].map(type => mkv.tracks.filter(t => t.type === type)), one = v[0], two = sound && a[nth]
      if (!one?.plain || two && !two.plain) throw Error("packed tracks")
      const third = inside === undefined ? undefined : mkv.tracks[inside], reading = third?.type === 17 && (third.plain || third.zip) ? linesOf(third) : null
      const words: Words | undefined = reading ? {text: reading.text, fonts: () => mkv.fonts().catch(() => []), told: null} : undefined
      let early: {at: number, bytes: Promise<Bytes>} | null = null
      return {...file, words, length: mkv.length, ready: async at => { early = {at, bytes: mkv.from(at)}; await (await early.bytes).see(1 << 20) },
        async* packets(from) {
          const bytes = await (early?.at === from ? early.bytes : mkv.from(from))
          early = null
          let started = false
          try {
            for await (const b of mkv.blocks(bytes, [one.number, two?.number ?? -1, reading ? third!.number : -1])) {
              if (b.track === one.number) { if (started ||= b.key) yield ["video", new lib.EncodedPacket(b.data, b.key ? "key" : "delta", b.time, one.step)] }
              else if (reading && b.track === third!.number) { const data = third!.zip ? await unzip(b.data) : b.data; if (reading.add(data, b.time, b.lasts)) words!.told?.() }
              else yield ["audio", new lib.EncodedPacket(b.data, "key", b.time, two!.step)]
            }
          } finally { bytes.close() }
        }}
    }
    const length = await input.getDurationFromMetadata() ?? await input.computeDuration(), see = new lib.EncodedPacketSink(picture!), hear = track && new lib.EncodedPacketSink(track)
    const keyAt = async (at: number) => await see.getKeyPacket(at) ?? await see.getFirstKeyPacket()
    return {...file, length, ready: keyAt, async* packets(from) {
      const key = await keyAt(from), first = hear && (await hear.getPacket(key?.timestamp ?? from) ?? await hear.getFirstPacket())
      const v = key && see.packets(key), a = first && hear.packets(first)
      try {
        let one = await v?.next(), two = await a?.next()
        while (one && !one.done || two && !two.done)
          if (!two || two.done || one && !one.done && one.value.timestamp <= two.value.timestamp) { yield ["video", one!.value as Packet]; one = await v!.next() }
          else { yield ["audio", two.value]; two = await a!.next() }
      } finally { v?.return(); a?.return() }
    }}
  } catch (e) { close(); throw e }
}

// ---------- MP4 pieces
const numbers = (...list: number[]) => { const b = new DataView(new ArrayBuffer(list.length * 4)); list.forEach((n, i) => b.setUint32(i * 4, n)); return new Uint8Array(b.buffer) }
function atom(name: string, ...inside: Uint8Array[]) {
  const size = inside.reduce((n, b) => n + b.length, 8), all = new Uint8Array(size)
  all.set(numbers(size)); for (let i = 0; i < 4; i++) all[4 + i] = name.charCodeAt(i)
  let at = 8; for (const b of inside) { all.set(b, at); at += b.length }
  return all
}
/** What comes before the pieces: which formats they are in. Mediabunny writes it, from a first packet. */
async function heading(lib: Bunny, kind: "video" | "audio", codec: any, first: Packet, config: any) {
  const parts: Uint8Array[] = [], keep = (b: Uint8Array) => { parts.push(b.slice()) }
  const output = new lib.Output({target: new lib.NullTarget(), format: new lib.Mp4OutputFormat({fastStart: "fragmented", onFtyp: keep, onMoov: keep})})
  const source = kind === "video" ? new lib.EncodedVideoPacketSource(codec) : new lib.EncodedAudioPacketSource(codec)
  kind === "video" ? output.addVideoTrack(source as import("mediabunny").EncodedVideoPacketSource) : output.addAudioTrack(source as import("mediabunny").EncodedAudioPacketSource)
  await output.start()
  await source.add(first.clone({timestamp: 0}), {decoderConfig: config})
  await output.finalize()
  const bytes = new Uint8Array(await new Blob(parts as BlobPart[]).arrayBuffer())
  let at = 0; while (String.fromCharCode(...bytes.subarray(at, at + 4)) !== "mdhd") if (++at > bytes.length) throw Error("no heading")
  return {bytes, scale: new DataView(bytes.buffer).getUint32(at + (bytes[at + 4] ? 24 : 16))}
}
/** One piece, from packets in the order they are decoded. */
function piece(packets: Packet[], scale: number, turn: number): Piece {
  const shown = packets.map(p => Math.round(p.timestamp * scale)), order = [...shown].sort((a, b) => a - b)
  const last = packets[shown.indexOf(order.at(-1)!)], end = order.at(-1)! + Math.max(1, Math.round(last.duration * scale) || Math.round((order.at(-1)! - order[0]) / Math.max(1, order.length - 1)))
  const rows = packets.flatMap((p, i) => [(order[i + 1] ?? end) - order[i], p.data.length, p.type === "key" ? 0x2000000 : 0x1010000, shown[i] - order[i]])
  const moof = (at: number) => atom("moof", atom("mfhd", numbers(0, turn)), atom("traf", atom("tfhd", numbers(0x20000, 1)), atom("tfdt", numbers(0x1000000, Math.floor(order[0] / 2 ** 32), order[0])), atom("trun", numbers(0x1000f01, packets.length, at, ...rows))))
  const top = moof(moof(0).length + 8)
  const bytes = new Uint8Array(top.length + 8 + packets.reduce((n, p) => n + p.data.length, 0))
  bytes.set(top); bytes.set(numbers(bytes.length - top.length), top.length); bytes.set([109, 100, 97, 116], top.length + 4)
  let at = top.length + 8; for (const p of packets) { bytes.set(p.data, at); at += p.data.length }
  return {bytes, from: order[0] / scale, to: end / scale}
}

// ---------- sound the browser can't play becomes AAC
/** Films keep times in whole milliseconds, but the sound comes in finer slices. Placing each at its own time would leave clicks,
 * so slices follow each other exactly, unless the file really has a gap. */
function inLine() {
  let next: number | null = null
  return (s: import("mediabunny").AudioSample) => {
    if (next !== null && Math.abs(s.timestamp - next) < .1) s.setTimestamp(next)
    next = s.timestamp + s.numberOfFrames / s.sampleRate
  }
}
/** 6.1 and 7.1 become 5.1, with the extra speakers mixed into the ones behind you. */
function toSix(lib: Bunny, s: import("mediabunny").AudioSample) {
  const from = s.numberOfChannels, n = s.numberOfFrames
  if (from <= 6) return s
  const all = new Float32Array(n * from), out = new Float32Array(n * 6), half = Math.SQRT1_2
  s.copyTo(all, {planeIndex: 0, format: "f32"})
  for (let i = 0, a = 0, b = 0; i < n; i++, a += from, b += 6) {
    for (let c = 0; c < 4; c++) out[b + c] = all[a + c]
    // 7.1 ends with back left, back right, side left, side right; 6.1 with back, side left, side right
    out[b + 4] = from === 7 ? all[a + 5] + half * all[a + 4] : half * (all[a + 4] + all[a + 6])
    out[b + 5] = from === 7 ? all[a + 6] + half * all[a + 4] : half * (all[a + 5] + all[a + 7])
  }
  const six = new lib.AudioSample({format: "f32", sampleRate: s.sampleRate, numberOfChannels: 6, timestamp: s.timestamp, data: out})
  s.close()
  return six
}
async function toAAC(lib: Bunny, {channels, rate, lower}: Sound, onEncodedPacket: (p: Packet, meta?: EncodedAudioChunkMetadata) => void) {
  const source = new lib.AudioSampleSource({codec: "aac", quality: new lib.Quality({bitrate: channels * 64000}), ...(lower && {transform: {sampleRate: rate}}), onEncodedPacket})
  const output = new lib.Output({target: new lib.NullTarget(), format: new lib.Mp4OutputFormat({fastStart: "fragmented"})})
  output.addAudioTrack(source); await output.start()
  return {source, output}
}
/** Takes the file's own sound and gives out AAC as it's ready. */
async function asAAC({lib, sound}: Pick<Opened, "lib" | "sound">) {
  const {codec, config} = sound!, Decoder = (lib as any).decoders.find((d: any) => d.supports(codec, config))
  if (!Decoder) throw Error("no decoder for " + codec)
  let known: unknown, made: [Packet, unknown][] = [], last: Promise<unknown> = Promise.resolve(), wrong: unknown
  const {source, output} = await toAAC(lib, sound!, (p, meta) => { known ??= meta?.decoderConfig; made.push([p, known]) })
  const place = inLine()
  const decoder = Object.assign(new Decoder(), {codec, config, onError: (e: unknown) => { wrong = e }, onSample: (sample: import("mediabunny").AudioSample) => { place(sample); const s = toSix(lib, sample); last = last.then(() => source.add(s)).finally(() => s.close()); last.catch(e => { wrong = e }) }})
  await decoder.init()
  return {
    async add(p: Packet) { await decoder.decode(p); await last; if (wrong) throw wrong; return made.splice(0) },
    async end() { await decoder.flush(); await last; await output.finalize(); return made.splice(0) },
    close() { try { decoder.close() } catch {} if (output.state !== "finalized") output.cancel().catch(() => {}) },
  }
}

/** Plays an opened file in a video element. Skipping works as with any other video. */
async function runFile(video: HTMLVideoElement, file: Opened, start: number, failed: (e: Error) => void) {
  const {lib, sound} = file, media = new Pieces!(), address = URL.createObjectURL(media)
  let turn = 0, over = false, begun = start, wakeUp = () => {}, unwatch = () => {}
  type Lane = {buffer: SourceBuffer, to: number, busy: Promise<unknown>, let?: () => void, kind: "video" | "audio", codec: string, scale: number}
  const lanes: Lane[] = []
  const stop = () => { if (over) return; over = true; turn++; wakeUp(); unwatch(); video.removeEventListener("seeking", seeking); video.removeEventListener("timeupdate", moved); URL.revokeObjectURL(address); file.close(); video.disableRemotePlayback = false }
  const fail = (e: unknown) => { if (!over) { console.warn("engine", e); failed(e as Error) } }

  // Our H.265 decoder has to be faster than the film. On a computer where it isn't, the media server converts instead, from now on.
  const ours = file.video.ours, large = (file.video.config.codedWidth ?? 0) > 2048
  if (ours) {
    let film = 0, took = 0, had = 0
    unwatch = (await taught!.lib).subscribeSegmentStat(s => {
      film += s.segDurMs * .8; took += s.totalMs / CORES   // a part of each stretch may only be there for the next
      const has = lanes[0].buffer.buffered, left = has.length ? has.end(has.length - 1) - video.currentTime : 0
      if (++had >= CORES && left < 10 && (film < took / 2 || had > CORES && film > 3000 && film < took * 1.1)) {   // far too slow shows sooner
        const what = large ? "hevc-4k" : "hevc-slow"
        store.set(what, "1"); CAN.splice(CAN.indexOf(what) >>> 0, 1)   // shortcut: for good, even if the computer was only busy; forget it after a while if people miss it
        fail(Error("H.265 is too slow on this computer"))
      }
      if (film > 20000) { film /= 2; took /= 2 }
    })
  }

  const change = (lane: Lane, what: (b: SourceBuffer) => void) => lane.busy = lane.busy.catch(() => {}).then(() => new Promise<void>((ok, no) => {
    if (over || media.readyState === "closed") return ok()
    lane.let = ok
    const done = (f: () => void) => () => { lane.buffer.removeEventListener("updateend", good); lane.buffer.removeEventListener("error", bad); f() }
    const good = done(ok), bad = done(() => no(Error("the browser refused a piece")))
    lane.buffer.addEventListener("updateend", good); lane.buffer.addEventListener("error", bad)
    try { what(lane.buffer) } catch (e) { done(() => no(e))() }
  }))
  // Letting go of video always goes on to the next whole picture. Up to one that has been shown already, or the part that's playing would go too.
  let whole: number[] = [], ahead = AHEAD
  const free = async (lane: Lane, before: number) => {
    const edge = Math.max(-1, ...whole.filter(at => at <= before)), has = lane.buffer.buffered
    if (!has.length || edge <= has.start(0) + .1) return
    whole = whole.filter(at => at >= edge)
    await change(lane, b => b.remove(0, edge - .001))
  }
  const put = async (lane: Lane, bytes: Uint8Array<ArrayBuffer>, mine: number) => {
    for (let stuck = 0; ;) try { return await change(lane, b => b.appendBuffer(bytes)) } catch (e) {
      if ((e as Error).name !== "QuotaExceededError") throw e
      ahead = Math.max(6, Math.min(ahead, lane.to - video.currentTime - 1))   // very large films: keep less from now on
      await free(lane, video.currentTime - .5)   // full: let go of what has been watched, then try again
      await new Promise(ok => setTimeout(ok, 500))
      if (mine !== turn) return
      if (!video.paused && video.readyState < 3 && ++stuck > 10) throw Error(TOO_LARGE)   // not even one stretch fits, so let the server make it smaller
    }
  }
  const feed = async (from: number, mine: number) => {
    let count = 0
    const groups = new Map(lanes.map(l => [l.kind, {lane: l, list: [] as Packet[], most: -Infinity, config: undefined as unknown}]))
    let before: Packet[] = []
    const flush = async (g: {lane: Lane, list: Packet[], config: unknown}) => {
      let list = g.list.splice(0)
      const {lane} = g
      if (!list.length || mine !== turn) return
      if (!lane.scale) { const head = await heading(lib, lane.kind, lane.codec, list[0], g.config); lane.scale = head.scale; await put(lane, head.bytes, mine) }
      if (ours && lane.kind === "video") { const all = alone(lib, list, before); before = list.slice(list.findLastIndex(p => p.type === "key")); list = all; whole.push(list[0].timestamp) }
      else if (lane.kind === "video") for (const p of list) if (p.type === "key") whole.push(p.timestamp)
      const next = piece(list, lane.scale, ++count)
      if (mine !== turn) return
      await put(lane, next.bytes, mine)
      if (mine === turn) lane.to = next.to
      if (lane.buffer.buffered.length && lane.buffer.buffered.start(0) < video.currentTime - BEHIND * 2) await free(lane, video.currentTime - BEHIND)
    }
    const collect = async (kind: "video" | "audio", packet: Packet, config: unknown) => {
      const g = groups.get(kind)
      if (!g) return
      g.config ??= config
      // Pieces end where nothing still to come is shown earlier, and grow once there is enough to play.
      if (ours && kind === "video") { if (packet.type === "key" && g.list.length && packet.timestamp - g.list[0].timestamp > (g.lane.to - video.currentTime > 2 ? 3 : .5)) await flush(g) }
      else if (g.list.length && packet.timestamp > g.most && packet.timestamp - g.list[0].timestamp > (g.lane.to - video.currentTime > 4 ? 1 : .15)) await flush(g)
      g.list.push(packet); g.most = Math.max(g.most, packet.timestamp)
    }
    const spare = file.spare
    file.spare = undefined
    const aac = sound && !sound.same ? await (spare ?? asAAC(file)) : null
    try {
      for await (const [kind, packet] of file.packets(from)) {
        if (mine !== turn) return
        while (packet.timestamp > video.currentTime + ahead && mine === turn) await new Promise<void>(ok => { wakeUp = ok; setTimeout(ok, 1000) })
        if (kind === "video") await collect(kind, packet, file.video.config)
        else if (!aac) await collect(kind, packet, sound!.config)
        else for (const [p, c] of await aac.add(packet)) await collect(kind, p, c)
      }
      if (aac && mine === turn) for (const [p, c] of await aac.end()) await collect("audio", p, c)
      for (const g of groups.values()) await flush(g)
    } finally { aac?.close() }
  }
  const go = async (at: number) => {
    const mine = ++turn; wakeUp()
    begun = at; for (const l of lanes) l.to = at
    if (ours && mine > 1) { lanes[0].buffer.abort(); lanes[0].let?.() }   // what the decoders were busy with isn't needed any more
    try {
      await feed(at, mine)
      if (mine !== turn || over) return
      if (ours) while (mine === turn && !over && (b => !b.length || b.end(b.length - 1) < lanes[0].to - .3)(lanes[0].buffer.buffered)) await new Promise(ok => setTimeout(ok, 250))   // the last stretches are still being decoded
      if (mine !== turn || over) return
      for (const l of lanes) l.to = Infinity
      if (media.readyState === "open") media.endOfStream()
    } catch (e) { if (mine === turn) fail(e) }
  }
  const loaded = (at: number) => at >= begun && lanes.every(l => at <= l.to && [...Array(l.buffer.buffered.length).keys()].some(i => l.buffer.buffered.start(i) <= at + .1 && l.buffer.buffered.end(i) > at))
  const seeking = () => { const at = video.currentTime; if (Math.abs(at - begun) > .01 && !loaded(at)) go(at) }
  const moved = () => wakeUp()

  video.disableRemotePlayback = true   // iPhones only allow this way of playing without AirPlay
  video.src = address
  await new Promise(ok => media.addEventListener("sourceopen", ok, {once: true}))
  if (over) return {stop, ours}
  media.duration = file.length
  const add = (kind: "video" | "audio", codec: string, name: string) => lanes.push({kind, codec, scale: 0, to: 0, busy: Promise.resolve(), buffer: media.addSourceBuffer(`${kind}/mp4; codecs="${name}"`)})
  add("video", file.video.codec, file.video.config.codec)
  if (sound) sound.same ? add("audio", sound.codec, sound.config!.codec) : add("audio", "aac", "mp4a.40.2")
  if (start) video.currentTime = start
  video.addEventListener("seeking", seeking); video.addEventListener("timeupdate", moved)
  go(start)
  return {stop, ours}
}
