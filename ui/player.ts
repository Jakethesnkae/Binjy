// The player. ui.js loads before this, room.js after it.
const video = document.getElementById("video") as HTMLVideoElement
let room: Room | null = null   // the watch-together room this page is in, kept by room.js
// ---------- what this browser can do
// Asked once. The media server then sends the file as it is, or copies the picture, instead of converting it.
const CAN = (() => {
  const Source = window.ManagedMediaSource ?? window.MediaSource
  const both = (type: string) => video.canPlayType(type) === "probably" && !!Source?.isTypeSupported(type)
  const picture: Record<string, string> = {"h264-10": "avc1.6e0028", hevc: "hvc1.1.6.L120.90", "hevc-10": "hvc1.2.4.L153.B0", av1: "av01.0.08M.08", vp9: "vp09.00.10.08"}
  const sound: Record<string, string> = {opus: "opus", flac: "flac", ac3: "ac-3", eac3: "ec-3"}
  const mkv: Record<string, string> = {h264: "avc1.640028, mp4a.40.2", hevc: "hvc1.1.6.L120.90, mp4a.40.2", av1: "av01.0.08M.08, opus", vp9: "vp09.00.10.08, opus"}
  return [...Object.keys(picture).filter(k => both(`video/mp4; codecs="${picture[k]}"`)), ...Object.keys(sound).filter(k => both(`audio/mp4; codecs="${sound[k]}"`)),
    ...Object.keys(mkv).filter(k => video.canPlayType(`video/x-matroska; codecs="${mkv[k]}"`) === "probably").map(k => "mkv:" + k)]
})()
// iPhones show only the bare video in full screen, so subtitles have to be part of the picture there. Not in the app, which has its own full screen.
const DRAWS = (APP || !!document.fullscreenEnabled) && !!window.OffscreenCanvas && !!window.WebAssembly && "requestVideoFrameCallback" in video
const HOW: Record<string, string> = {original: "Direct Play", copy: "Direct Stream", convert: "Transcode"}

let spare = ""   // what Android's own player couldn't show, so the page does
const ask = async (source: Source, plain?: boolean) => api<Play>(source.room ? "/api/room/play" : "/api/play", {...source, device: thisDevice.id, name: calledName(), quality: source.small ? 4000 : prefs.quality || 0, ...(plain ? {} : {can: !OWN ? [...CAN, ...(await mayLook() ? ["home"] : []), ...(await atHomeWith(source.server) ? ["near"] : [])] : EXO && spare === JSON.stringify(source) ? CAN : [...CAN, "everything", ...(OWN.home ? ["home"] : []), ...(await atHomeWith(source.server) ? ["near"] : []), ...(EXO ? ["simple subtitles"] : [])], draw: DRAWS})})
// Whether the app's own player shows it. The one on Android only takes originals.
const byApp = (p: Play) => !!OWN && (!EXO || !!p.pick)

// ---------- straight from the media server
// Video comes from the person's own Plex, Jellyfin, Emby or Silo when this browser can get to it, and otherwise through Mizly.
const reached = new Map<string, Promise<boolean>>()
// Something in between can be wrong for a moment, so a server that couldn't be used directly gets another chance later.
const roundabout = (address: string) => { const {origin} = new URL(address), no = Promise.resolve(false); reached.set(origin, no); setTimeout(() => { if (reached.get(origin) === no) reached.delete(origin) }, 600000) }
function reachable(address: string, app = false) {
  const {origin, protocol} = new URL(address)
  if (app) return reached.get(origin) ?? Promise.resolve(true)   // not a browser, so it just tries
  if (location.protocol === "https:" && protocol !== "https:") return Promise.resolve(false)   // browsers refuse to mix the two
  if (!reached.has(origin)) reached.set(origin, fetch(origin, {mode: "no-cors", cache: "no-store", credentials: "omit", signal: AbortSignal.timeout(4000)}).then(() => true, () => false))
  return reached.get(origin)!
}

// The same server at home first, if it answers there.
async function whereFrom(p: Play) {
  if (p.here) return {from: new URL(p.url, location.href).href, how: "on this device"}
  if (!byApp(p) && throughHere()) return {from: p.url, how: ""}
  const home = p.home && (byApp(p) || !OWN) && await (p.found ??= HOME!.home(p.home).catch(() => ""))
  if (home && await reachable(home, true)) return {from: home + p.home!.at, how: "from your home network"}
  return p.direct && await reachable(p.direct, byApp(p)) ? {from: p.direct, how: "direct"} : {from: p.url, how: ""}
}

/** Whether this device is in the same home as someone's own Plex, which then allows more. */
async function atHomeWith(server?: string) {
  const h = server && homes[server], at = h && HOME && await mayLook() && await HOME.home(h).catch(() => "")
  return !!at && await reachable(at, true)
}

// Plex goes by who asks and tells to know whether someone is at home, so this device does both itself, the same way the film comes in.
// It gives what Plex said, "" if a page isn't allowed to see that, and null if it didn't get there.
async function toPlex(p: Play, path?: string): Promise<string | null> {
  if (!path || !p.plex) return null
  const home = p.home && (byApp(p) || !OWN) && await p.found
  if (home && HOME && !OWN && await reachable(home, true)) return fetch(home + path, {mode: "no-cors", credentials: "omit", cache: "no-store", keepalive: true, signal: AbortSignal.timeout(8000)}).then(() => "", () => null)
  if (home && HOME && await reachable(home, true)) {
    const got = await HOME.carry({key: "", ...p.home!, method: "GET", path, headers: {Accept: "application/json"}, body: ""}).catch((): Fetched => ({status: 0})), {data} = got
    return got.status < 200 || got.status > 299 ? null : typeof data === "string" ? atob(data) : new TextDecoder().decode(data)
  }
  if (!p.base || !p.direct || !await reachable(p.direct, byApp(p))) return null
  return fetch(p.base + path, {mode: "no-cors", credentials: "omit", cache: "no-store", keepalive: true, signal: AbortSignal.timeout(8000)}).then(() => "", () => null)
}
/** Says where someone is in the film. What Plex doesn't hear from here, it hears from Mizly. */
async function tellPlex(p: Play, state: string, at: Where) {
  if (!p.plex || !(at.length > 0)) return false
  const ms = (s: number) => String(Math.round(s * 1000)), [said] = await Promise.all([toPlex(p, p.plex.timeline + "&" + new URLSearchParams({state, time: ms(at.at), duration: ms(at.length)})), toPlex(p, state === "stopped" ? p.plex.stop : p.plex.ping)])
  return p.told = said !== null
}

// The media server remembers where its own people are, so any other app of theirs goes on from there.
type Where = {at: number, length: number, paused: boolean}
const place = (): Where => ({at: video.currentTime, length: Number.isFinite(video.duration) ? video.duration : 0, paused: video.paused})
async function tell() {
  const p = play, at = place()
  if (!p) return
  const told = await tellPlex(p, at.paused ? "paused" : "playing", at)
  if (play === p) api("/api/ping/" + p.play, {...at, told, from: p.way}).catch(() => {})
}
function forget(p?: Play | null, at?: Where) {
  if (!p) return
  const told = p.told && at && tellPlex(p, "stopped", at)
  return Promise.all([told, fetch("/api/stop/" + p.play, {method: "POST", keepalive: true, headers: {"Content-Type": "application/json"}, body: JSON.stringify({...at, told: p.told, from: p.way})}).catch(() => {})]).then(() => { if (at?.length) outOfDate() })   // now that the server knows. One that was only got ready changes nothing
}

/** Asks Plex for the film, before opening it. Gives false if Plex refuses. */
const allowed = (p: Play) => p.allowed ??= (async () => {
  if (!p.plex?.ask || !(await whereFrom(p)).how) return true
  const refused = (said: string | null) => Number(said?.match(/"?generalDecisionCode"?[:=]\s*"?(\d+)/)?.[1]) > 1000
  return !(refused(await toPlex(p, p.plex.ask)) && refused(await toPlex(p, p.plex.ask + "&hasMDE=1&subtitles=none&subtitleStreamID=0")))   // some versions only take it the other way
})()

// Settles how a title will play while its page is still being read, so pressing Play starts it at once.
// It only asks: the server doesn't open or convert anything until the player does.
let ready: {key: string, made: number, answer: Promise<Play | null>} | null = null
function prepare(source: Source, at = 0) {
  unprepare()
  ready = {key: JSON.stringify(source), made: performance.now(), answer: ask(source).then(p => { whereFrom(p); return p }).catch(() => null)}
}
function unprepare() { ready?.answer.then(forget); ready = null }
function take(source: Source) {
  if (!ready || ready.key !== JSON.stringify(source) || performance.now() - ready.made > 180000) return null
  const {answer} = ready
  ready = null
  return answer
}

// ---------- player
/** hls.js. Few films need it, so the page doesn't wait for it at the start. */
const hlsHere = new Promise<typeof Hls | undefined>(ok => {
  const tag = document.getElementById("hls"), here = () => ok(window.Hls)
  if (window.Hls || document.readyState === "complete") return here()
  tag?.addEventListener("load", here); addEventListener("load", here)
})
/** What goes on again and again, but only while the player is open. */
const beats: [() => unknown, number][] = []
let beating: number[] = []
const whileOpen = (does: () => unknown, every = 1000) => { beats.push([does, every]) }
const beat = (on: boolean) => { beating.forEach(clearInterval); beating = on ? beats.map(([does, every]) => setInterval(does, every)) : [] }
let trailer = false, hls: Hls | null = null, play: Play | null = null, pinger: number | undefined, session = 0, watching: {item: Item, source: Source} | null = null, drawing: {stop(): void, pen?: Pen, again?(): void} | null = null, pressed = 0
let behind: HTMLElement | null = null
async function openPlayer(title: string, source: Source, start = 0, item?: Item) {
  const answer = take(source)
  staySmall ? staySmall = false : grow()
  pressed = performance.now()
  closePlayer(true)
  playsOn = true
  watching = item ? {item, source} : null; trailer = !!source.extra
  if (item?.id !== timed) { timed = item?.id; late.sub = 0 }   // each file has its own
  if (item) askFinder(item.server)
  if (item && !room) copiesOf(item)   // so there's another one at hand, and the others hear where this one stopped
  if (box.hidden && !room && item) {   // not for the next episode, nor in a room, where everyone hears the same
    if (prefs.keepSpeed) setSpeed(prefs.speed ?? 1)
    if (typeof sleepAt === "number" && Date.now() > sleepAt) sleepAt = null   // it ran out while nothing played
    if (prefs.sleep && sleepAt === null) sleepAt = Date.now() + prefs.sleep * 6e4
  }
  if (box.hidden && !mini && OWN && APP && !TV && prefs.sideways !== false && innerWidth < innerHeight) void box.requestFullscreen().catch(() => {})   // the phone turns by itself
  // The button that was pressed stays behind the film. With the keyboard still on it, a space would start the film over instead of pausing it.
  const held = document.activeElement as HTMLElement
  if (!mini && held !== document.body && !box.contains(held)) { behind = held; held.blur() }
  passing?.skipTransition(); box.hidden = false; beat(true); box.classList.add("busy"); wake(); if (!mini) document.body.classList.add("watching"); $("what").textContent = title; $("name").textContent = item?.kind === "movie" ? item.title : title; $("people").textContent = ""
  tellSystem(); dressSkips(); $("facts").replaceChildren(...[item?.year, item?.rated].filter(Boolean).map(t => el("span", {}, String(t)))); dressBar()
  $("shrink").hidden = !mayShrink(); $("share").hidden = !room; $("seats").hidden = !room
  const mine = session
  try { await begin(source, start, false, answer) } catch (e) { if (mine !== session) return; throw e }   // the person is watching something else by now
  if (!room) video.play().catch(() => {})
}
const FORMATS: Record<string, string> = {hevc: "H.265", h264: "10-bit H.264", av1: "AV1", vp9: "VP9", vc1: "VC-1", mpeg2video: "MPEG-2"}
let toldCant = false
let playsOn = true   // whether it plays again by itself once it's back: not if the person paused
video.addEventListener("pause", () => { if (play && video.readyState && !video.error && !video.ended) playsOn = false })
video.addEventListener("play", () => { playsOn = true })
let failed = {key: "", at: 0}, own = false, playOwn = (_: Loading) => {}, useOwn = (_: boolean) => {}   // set by mpv.ts; own: the app's player has the picture now
let starting = 0   // where the video that's still loading will start
const whereNow = () => video.readyState ? video.currentTime : starting
async function begin(source: Source, start: number, plain?: boolean, answer?: Promise<Play | null> | null) {
  const mine = session
  starting = start
  const p = await answer ?? await ask(source, plain)
  const {from, how} = await whereFrom(p), direct = !!how
  const drop = () => forget(p)
  if (mine !== session) return drop()
  // Only for video that has to come through Mizly: when that's busy it gets smaller, and when it's full nobody new can start.
  if (!direct && p.left === "full") { drop(); throw Error("Too many people are watching through Mizly right now. Try again in a few minutes. Servers this device can reach directly still work") }
  if (!direct && p.left === "low" && !source.small && !(prefs.quality && prefs.quality <= 4000)) { drop(); toast("Mizly is busy, so this plays in 720p"); source.small = true; return begin(source, start, plain) }
  const may = await allowed(p)
  if (mine !== session) return drop()
  if (!may) { drop(); roundabout(from); return begin(source, start, plain) }
  p.way = how === "direct" ? how : how ? "home" : ""
  play = p; useOwn(byApp(p))
  if (p.why) toast(`Your media server didn't allow the original (${p.why}), so it is converting it.`)
  if (p.cant && !toldCant) { toldCant = true; toast(`This browser can't show this video's ${FORMATS[p.cant] ?? p.cant} format, so your media server converts it.`) }
  let retries = 3
  // What to do when it stops: the same once more, then around a connection that doesn't work, then a plain conversion that plays everywhere.
  const broken = (text: string, why: {route?: boolean} = {}) => {
    if (mine !== session || play !== p) return
    const at = whereNow() || start, on = own ? !video.paused || !!video.error || video.readyState < 1 : playsOn   // the apps' own players pause by themselves when something fails
    const key = JSON.stringify(source), before = failed.key === key && performance.now() - failed.at < 60000, went = video.readyState > 0
    failed = {key, at: performance.now()}; playsOn = on
    const aside = own && EXO && !went && !why.route
    const again = !aside && (went || own) && !before   // mpv opens nearly everything, so it gets a second try even if it never started
    const around = !again && !aside && direct && (!!why.route || !!plain)
    if (aside) { spare = key; console.info("the page plays it instead:", video.error?.message) }
    if (!again && !around && !aside && plain) return playerFail(Error(text))
    if (around) roundabout(from)
    if (own && !again && !around && !aside) toast(`The original didn't open${video.error?.message ? ` (${video.error.message})` : ""}, so your server is converting it. Quality and HDR are lower.`)
    unload(); box.classList.add("busy"); pressed = performance.now()
    begin(source, at, again || around || aside ? plain : true).then(() => { if (!room && on) video.play().catch(() => {}) }).catch(playerFail)
  }
  p.broken = broken
  video.onerror = () => { if ((own || video.getAttribute("src")) && !hls) (own && EXO ? Promise.resolve(video.error?.code !== 2) : arrives()).then(ok => broken("This browser can't play the video.", {route: !ok})) }
  // Whether the file can be fetched at all, or only can't be shown. Only the first is a reason to go around.
  const arrives = () => fetch(from, {headers: {Range: "bytes=0-0"}, cache: "no-store", signal: AbortSignal.timeout(5000)}).then(r => { r.body?.cancel(); return r.ok }, () => false)
  if (own) {
    const whole = (path: string) => new URL(path, location.href).href
    playOwn({url: whole(from), start, pick: p.pick, subs: p.subs ? whole(`/play/${p.play}/-/subs`) : undefined})
  } else if (p.hls && (await hlsHere)?.isSupported()) {
    if (mine !== session) return
    // The media server's sign-in is in the address, but its playlists don't always repeat it.
    const [name, pass] = direct ? [...new URL(from).searchParams].find(([k]) => k === "X-Plex-Token" || k === "ApiKey" || k === "api_key") ?? [] : []
    const xhrSetup = name && ((x: XMLHttpRequest, url: string) => {
      const at = new URL(url)
      if (at.origin === new URL(from).origin && !at.searchParams.has(name)) { at.searchParams.set(name, pass!); x.open("GET", at.href, true) }
    })
    hls = new Hls({...(xhrSetup && {xhrSetup}), startPosition: start, startFragPrefetch: true, maxBufferLength: 60, maxMaxBufferLength: 120, backBufferLength: 60, manifestLoadingTimeOut: 60000, fragLoadingTimeOut: 60000})
    hls.on(Hls.Events.ERROR, (_, e) => {
      if (!e.fatal || !hls) return
      if (direct && video.readyState < 1 || e.details === Hls.ErrorDetails.MANIFEST_INCOMPATIBLE_CODECS_ERROR || e.details === Hls.ErrorDetails.BUFFER_ADD_CODEC_ERROR || !retries--) return broken("The video stopped loading. Go back and try again.", {route: e.type === Hls.ErrorTypes.NETWORK_ERROR})
      e.type === Hls.ErrorTypes.MEDIA_ERROR ? hls.recoverMediaError() : hls.startLoad()
    })
    hls.loadSource(from); hls.attachMedia(video)
  } else {
    video.src = from
    if (start) video.addEventListener("loadedmetadata", () => { if (play === p) video.currentTime = start }, {once: true})
  }
  video.addEventListener("playing", () => {
    if (play === p) $("how").textContent = `${HOW[p.how] ?? ""}, ${((performance.now() - pressed) / 1000).toFixed(1)} s to start${how && ", " + how}`
    dressBar(); tell(); void knowLooks(p)
  }, {once: true})
  if (p.subs && (!own || EXO)) draws(p).catch(e => { console.warn("subtitles", e); if (play === p) broken("The subtitles couldn't be shown.") })
  if (source.second) drawSecond()
  nightSound()
  pinger = setInterval(tell, 10000)
}
// A connection can die without a word, such as when changing from Wi-Fi to mobile data. The browser would wait forever.
let still = {sign: "", since: 0}
whileOpen(() => {
  const all = video.buffered, sign = `${session} ${video.currentTime} ${all.length && all.end(all.length - 1)}`, now = performance.now()
  if (sign !== still.sign || !play || own || hls || video.paused || video.ended || video.readyState > 2) return void (still = {sign, since: now})
  if (now - still.since > 15000) { still.since = now; play.broken?.("The video stopped loading. Go back and try again.", {route: true}) }
})
// Lets go of the video but stays in the player.
function unload() {
  const at = place()
  clearInterval(pinger); stay()
  drawing?.stop(); drawing = null; above?.stop(); above = null
  hls?.destroy(); hls = null;
  video.onerror = null; video.removeAttribute("src"); video.load()
  forgetLooks(); void forget(play, at); play = null; $("how").textContent = ""
}
function closePlayer(another?: boolean) {
  session++
  document.querySelector<HTMLDialogElement>("dialog.pop")?.close()
  const {at, length} = place()
  if (play && watching && length) { news.set(watching.item.id, at > length * .9 ? {seen: true, percent: 0} : {percent: Math.round(at / length * 100)}); onWatched?.(watching.item.id, at > length * .9 ? 0 : at); tellOthers(watching.item, {at, length, paused: true}); outOfDate() }
  if (!another) gaveUp.clear()
  unload(); unprepare()
  if (!another) { grow(); queue = []; together_ = ""; leading = false; speed = video.defaultPlaybackRate = 1 }
  box.hidden = true; beat(false); document.body.classList.remove("watching"); coming = null; if (!another) tellSystem(); if (!another && document.fullscreenElement) document.exitFullscreen().catch(() => {})
  if (!another) { if (behind?.isConnected && document.activeElement === document.body) behind.focus({preventScroll: true}); behind = null }
}

// ---------- subtitles, drawn over the video with their own fonts and positions
const LIB = new URL("/lib/jassub-2.5.39/", location.href).href   // the whole address, because a worker made below has none of its own
// Android's in-app browser never shows what a worker draws with WebGL or straight to the screen, so in the app the library has to do without both. The app's own test checks this.
let penCode: Promise<string> | undefined
const penWorker = () => !APP ? LIB + "worker.js" : penCode ??= (async () => URL.createObjectURL(new Blob([(await (await fetch(LIB + "worker.js")).text()).replace(/"webgl2?"/g, '"none"').replaceAll("desynchronized:!0", "desynchronized:!1")], {type: "text/javascript"})))().catch(e => { penCode = undefined; throw e })
async function draws(p: Play, second?: string) {
  const stopped = new AbortController()
  const mine: NonNullable<typeof drawing> = {stop() { stopped.abort(); this.pen?.destroy() }}
  second ? above = mine : drawing = mine
  const base = `/play/${p.play}/-/`, get = async (path: string) => {
    const r = await fetch(base + path, {signal: stopped.signal})
    if (!r.ok) throw Error("HTTP " + r.status)
    return r
  }
  const [{default: JASSUB}, r, workerUrl] = await Promise.all([import(LIB + "jassub.js") as Promise<{default: PenKind}>, get(second ? "second/" + encodeURIComponent(second) : "subs"), penWorker()])
  let text = "", shown = 0
  mine.again = () => { shown = 0; void update() }
  const update = async () => {
    const whole = text.slice(0, text.lastIndexOf("\n") + 1)   // never half a line
    if (whole.length === shown || !whole.includes("[Events]")) return
    shown = whole.length
    if (mine.pen) return mine.pen.renderer.setTrack(inLook(whole))
    const fonts = second ? [] : (await (await get("fonts")).json() as string[]).map(n => new URL(`${base}font/${n}`, location.href).href)
    if (stopped.signal.aborted) return
    mine.pen = new JASSUB({video, timeOffset: -late.sub, subContent: inLook(whole), fonts, queryFonts: false, defaultFont: "liberation sans",
      availableFonts: {"liberation sans": LIB + "default.woff2"}, workerUrl, wasmUrl: LIB + "jassub-worker.wasm", modernWasmUrl: LIB + "jassub-worker-modern.wasm",
      wasmWorkerUrl: LIB + "jassub-worker.js", modernWasmWorkerUrl: LIB + "jassub-worker-modern.js"})
    await mine.pen.ready
  }
  const reader = r.body!.pipeThrough(new TextDecoderStream()).getReader()
  try {
    for (let last = 0; ;) {
      const {done, value} = await reader.read()
      if (done) break
      text += value
      if (!mine.pen || performance.now() - last > 1500) { await update(); last = performance.now() }
    }
    await update()
  } catch (e) { if (!stopped.signal.aborted) throw e }
}
/** Subtitles that bring no look of their own, which is most of them, get the size and color someone chose. */
const inLook = (ass: string) => ass.replace(/^Style: Default,Arial,16,&Hffffff,/m, () => `Style: Default,Arial,${16 * (prefs.wordSize ?? 100) / 100},&H${(prefs.wordColor ?? "#ffffff").replace(/^#(..)(..)(..)$/, "$3$2$1")},`)
const WORD_SIZES: [number, string][] = [[75, "Small"], [100, "Normal"], [130, "Large"], [160, "Very large"], [200, "Huge"]]
const WORD_COLORS: [string, string][] = [["#ffffff", "White"], ["#ffe566", "Yellow"], ["#c8c8c8", "Gray"], ["#8ce99a", "Green"], ["#8fd3ff", "Blue"]]
const ownWords = () => ownList.some(s => s.name === "size")   // the computer apps have their own settings for this
function setWords(what: "wordSize" | "wordColor", to: number | string) { setPref(what, to); drawing?.again?.(); above?.again?.(); if (own && OWN) dressWords() }
const wordOptions = () => ownWords() ? [] : ([["wordSize", "Subtitle size", WORD_SIZES, 100], ["wordColor", "Subtitle color", WORD_COLORS, "#ffffff"]] as const).map(([what, title, all, usual]) =>
  option(title, what === "wordSize" ? "Styled subtitles, like in anime, keep their own style" : "", el("select", {className: "set", onchange: e => setWords(what, what === "wordSize" ? +e.target.value : e.target.value)}, ...all.map(([value, text]) => el("option", {value, selected: (prefs[what] ?? usual) === value}, text)))))

// ---------- the sleep timer
let sleepAt: number | "end" | null = null
const SLEEPS = [15, 30, 45, 60, 90, 120]
const sleepSays = () => sleepAt === null ? "Off" : sleepAt === "end" ? "After this title" : `In ${plural(Math.max(1, Math.round((sleepAt - Date.now()) / 6e4)), "minute", "minutes")}`
const sleepMenu = () => pop("Sleep timer", [{title: "Off", on: sleepAt === null, act: () => { sleepAt = null }}, {title: watching?.item.kind === "episode" ? "After this episode" : "After this title", on: sleepAt === "end", act: () => { sleepAt = "end"; toast("Stopping after this title") }},
  ...SLEEPS.map(m => ({title: `In ${m} minutes`, act: () => { sleepAt = Date.now() + m * 6e4; toast(`Pauses in ${m} minutes`) }}))])
whileOpen(() => {
  if (typeof sleepAt !== "number" || Date.now() < sleepAt) return
  sleepAt = null; stay()
  if (room || video.paused) return
  toggle(); toast("Paused by the sleep timer")
})

// ---------- the next episode, outside of rooms
let queue: Card[] = []   // what Play all goes through
let onWatched: ((id: string, at: number) => void) | null = null   // lets the page underneath show the new place
let upNext: {go(): void, timer: number} | null = null
function stay() { if (upNext) { clearInterval(upNext.timer); upNext = null; $("people").textContent = "" } }
video.addEventListener("pause", tell)
/** Every episode of the show that's playing, with the servers that have them. */
async function episodesOf(item: Item) {
  const series = await getItem(item.server, item.poster), own = allEpisodes(series, [])
  return {own, all: async () => allEpisodes(series, await copiesOf(series))}
}
/** What comes after this one: in the list they play, or else the show's next episode, also when only another server has it. */
let coming: {of: string, item: Promise<Item | null>, known?: Item, ahead?: boolean} | null = null
function upcoming() {
  const now = watching?.item
  if (!now || room || trailer) return null
  if (coming?.of === keyOf(now)) return coming
  const line = queue.findIndex(q => [q, ...q.also ?? []].some(a => keyOf(a) === keyOf(now)))
  if (line < 0 && now.kind !== "episode") return null
  const look = async () => {
    const after = (all: ReturnType<typeof allEpisodes>) => { const n = all.findIndex(e => keyOf(e) === keyOf(now)); return n < 0 ? undefined : all[n + 1] }
    const e = line >= 0 ? null : await episodesOf(now), then = line >= 0 ? queue[line + 1] : after(e!.own) ?? after(await e!.all())
    return then ? getItem(then.server, then.id) : null
  }
  const mine: NonNullable<typeof coming> = coming = {of: keyOf(now), item: look()}
  mine.item.then(next => { if (next) mine.known = next }, () => { if (coming === mine) coming = null })   // asked again the next time
  return mine
}
/** The same languages as in this one, also when they were chosen by hand. */
function sourceOf(next: Item): Source {
  const {item, source} = watching!
  return {server: next.server, id: next.id, ...(next.kind !== "episode" || item.poster !== next.poster ? usualTracks(next) : {audio: like(item.audio, source.audio, next.audio), sub: like(item.subs, source.sub, next.subs), second: like(item.subs, source.second, next.subs), ...(next.version && {file: next.version})})}
}
const playThis = (next: Item) => { staySmall = mini; return openPlayer(titleOf(next), sourceOf(next), 0, next).catch(playerFail) }
/** Near the end the next one is looked up and settled, so it starts at once. */
function getAhead(at: number, long: number) {
  if (!long || long - at > 75 || video.paused || sleepAt === "end") return
  const then = upcoming()
  if (!then || then.ahead) return
  then.ahead = true; then.item.then(next => { if (next && coming === then && then.of === keyOf(watching?.item ?? next)) prepare(sourceOf(next)) }, () => {})
}
const playNext = () => { const mine = session; upcoming()?.item.then(next => { if (mine !== session) return; next ? playThis(next) : toast("This is the last one") }, () => toast("The next episode couldn't be found")) }
video.addEventListener("ended", async () => {
  const mine = session
  if (!room && trailer) return closePlayer()
  if (room || !watching) return
  if (sleepAt === "end") { sleepAt = null; return toast("Stopped by the sleep timer") }
  const then = upcoming()
  if (!then) return
  try {
    const next = await then.item
    if (!next || mine !== session || !video.ended) return
    const go = () => playThis(next)
    if (prefs.stillThere !== false && performance.now() - usedAt > 2 * 36e5) {   // nobody touched anything for two hours
      const on = el("button", {onclick: go}, "Keep watching")
      stay(); $("people").replaceChildren("Are you still watching?", on); wake(); if (TV) on.focus()
      return
    }
    let left = prefs.nextIn ?? 10
    if (!left) return void go()
    const show = () => $("people").replaceChildren(left < 0 ? `Up next: ${titleOf(next)}` : `Up next in ${left} s: ${titleOf(next)}`, el("button", {onclick: go}, "Play now"), el("button", {onclick: stay}, "Stay here"))
    stay(); show(); wake()
    upNext = {go, timer: left < 0 ? 0 : setInterval(() => { if (--left) show(); else go() }, 1000)}
  } catch { toast("The next episode couldn't be found") }
})
/** The season, to pick another episode without leaving the film. */
async function episodeMenu() {
  const now = watching!.item, mine = session
  try {
    const e = await episodesOf(now), all = e.own.some(x => keyOf(x) === keyOf(now)) ? e.own : await e.all()
    if (mine !== session || box.hidden) return
    const here = all.find(x => keyOf(x) === keyOf(now)), seasons = [...new Set(all.map(x => x.season))]
    const list = (season: number | null | undefined): void => pop(seasons.length > 1 ? season === 0 ? "Specials" : `Season ${season ?? "?"}` : "Episodes", [
      ...all.filter(x => x.season === season).map(x => ({title: `${x.episode ?? "?"}. ${x.title}`, sub: x.seen ? "Watched" : "", on: x === here, act: () => { if (x !== here) getItem(x.server, x.id).then(playThis, e => toast(reason(e))) }})),
      ...(seasons.length > 1 ? [{title: "Other seasons", act: () => pop("Seasons", seasons.map(s => ({title: s === 0 ? "Specials" : `Season ${s ?? "?"}`, on: s === season, act: () => list(s)})))}] : [])])
    list(here?.season ?? seasons[0])
  } catch (e) { toast(reason(e)) }
}
/** What a lock screen, a headset and the keys of a keyboard show and do. */
function tellSystem() {
  const s = navigator.mediaSession, i = box.hidden ? null : watching?.item
  if (!s) return
  try {
    s.metadata = i && !room && typeof MediaMetadata !== "undefined" ? new MediaMetadata({title: i.kind === "episode" ? i.sub || i.title : i.title, artist: i.kind === "episode" ? [i.title, i.code].filter(Boolean).join("  ") : String(i.year || ""), artwork: [{src: new URL(picture(i.server, i.poster), location.href).href}]}) : null
    s.setActionHandler("nexttrack", i && !room && (queue.length || i.kind === "episode") ? playNext : null)
  } catch {}
}
const playerFail = async (e: unknown) => {
  const mine = session, at = whereNow()
  if (watching && !room && !box.hidden && await nextCopy(watching.item, watching.source, at) || mine !== session) return
  if (watching && !play && away(e)) return comeBack(watching.source, at)
  box.classList.remove("busy"); $("people").textContent = reason(e); wake()
}
/** The internet or the media server is gone. Keeps asking for a while, and then goes on from the same second. */
function comeBack(source: Source, at: number, tries = 0) {
  const mine = session
  const go = () => {
    clearTimeout(timer); removeEventListener("online", go)
    if (mine !== session || play) return
    reached.clear(); failed.key = ""   // what didn't work without a connection says nothing about the next one
    begin(source, at).then(() => { if (mine !== session) return; $("people").textContent = ""; if (!room && playsOn) video.play().catch(() => {}) }, e => { if (mine === session) away(e) && !play ? comeBack(source, at, tries + 1) : void playerFail(e) })
  }
  const over = tries > 40   // about 20 minutes
  const timer = over ? undefined : setTimeout(go, Math.min(30, 2 ** (tries + 1)) * 1000)
  if (!over) addEventListener("online", go)
  box.classList.toggle("busy", !over)
  $("people").replaceChildren(over ? "Couldn't reach the server" : "Connection lost. Reconnecting automatically", el("button", {onclick: go}, "Try now")); wake()
}
$("close").onclick = () => room ? backToLobby() : closePlayer()
addEventListener("pagehide", () => { leaveRoom(); closePlayer() })
addEventListener("pageshow", e => { if (e.persisted) route() })


// ---------- the player's own controls
const box = $("player"), seek = $("seek") as HTMLInputElement
let hiding: number | undefined, dragging = false
const volume = $("volume") as HTMLInputElement
const wake = () => {
  const was = box.classList.contains("quiet")
  box.classList.remove("quiet"); clearTimeout(hiding); if (was) draw()
  box.classList.toggle("asked", !!box.querySelector(":scope > .pop[open]"))   // as a class, because :has() for this made every change anywhere redo the whole page
  hiding = setTimeout(() => { if (!video.paused && !dragging && !topSheet()) box.classList.add("quiet") }, 3000)
}
// In a room these go to the room, and everyone's player follows it.
function toggle() {
  if (room) return roomToggle()
  if (upNext) return upNext.go()
  const go = video.paused
  if (go && prefs.again && video.readyState) video.currentTime = Math.max(0, video.currentTime - prefs.again)
  go ? video.play().catch(() => {}) : video.pause()
  share({do: go ? "play" : "pause", at: video.currentTime})
}
const seekTo = (at: number) => { stay(); at = Math.max(0, Math.min(at, video.duration || 0)); if (room) return roomSeek(at); const over = video.ended; video.currentTime = at; if (over) video.play().catch(() => {}); share({do: "seek", at}) }   // back from the end, it goes on
/** Far away in one go, which is often a slip. So there's a way back for a while. */
function leap(at: number) {
  const from = video.currentTime, mine = session
  seekTo(at)
  if (room || Math.abs(at - from) < 60) return
  const back = el("button", {onclick: () => { $("people").textContent = ""; seekTo(from) }}, `Back to ${clock(from)}`)
  $("people").replaceChildren(back); setTimeout(() => { if (mine === session && back.isConnected) $("people").textContent = "" }, 10000)
}
const skip = (s: number) => aimed(s) || seekTo((room ? roomPlace() : video.currentTime) + s)
function screen_() {
  if (document.fullscreenElement) return document.exitFullscreen()
  // iPhones only let the video itself go full screen.
  if (box.requestFullscreen) return box.requestFullscreen().catch(() => {})
  try { video.webkitEnterFullscreen?.() } catch {}   // it refuses until the film has come
}
const SKIPS = [5, 10, 15, 30, 60]
function goBack() { skip(-skipsBack()) }
function goAhead() { skip(skipsAhead()) }
function dressSkips() {
  for (const [id, by, text] of [["rewind", -skipsBack(), `Back ${skipsBack()} seconds`], ["forward", skipsAhead(), `Forward ${skipsAhead()} seconds`]] as const) { const b = $(id); b.replaceChildren(skipIcon(by)); b.ariaLabel = b.title = text }
}
const label = (id: string, name: Icon, text: string) => { $(id).replaceChildren(icon(name)); $(id).ariaLabel = $(id).title = text }
let passed: Item["marks"][number] | undefined
const SKIP_SAYS: Record<Item["marks"][number]["kind"], string> = {recap: "Skip recap", intro: "Skip intro", credits: "Skip credits"}
let lined = ""   // what the time says now
/** The line with where they are, and the time. */
function drawLine(at: number, long: number) {
  seek.max = String(long); if (!dragging) seek.value = String(at)
  const share = (t: number) => String(long ? Math.min(1, t / long) : 0)
  let got = 0
  for (let i = 0; i < video.buffered.length; i++) if (video.buffered.start(i) <= at + .5) got = video.buffered.end(i)
  seek.style.setProperty("--at", share(at)); seek.style.setProperty("--got", share(Math.max(at, got)))
  seek.setAttribute("aria-valuetext", clock(at))
  const ends = Date.now() + (long - at) / (video.playbackRate || 1) * 1000, now = [clock(at), long, Math.floor(ends / 6e4)].join()
  if (now === lined) return
  lined = now
  $("time").replaceChildren(el("span", {}, `${clock(at)} / ${clock(long)}`), ...(long ? [el("span", {}, `Ends ${new Date(ends).toLocaleTimeString([], {hour: "numeric", minute: "2-digit"})}`)] : []))
}
function draw() {
  const at = dragging ? +seek.value : video.currentTime, long = Number.isFinite(video.duration) ? video.duration : 0
  if (!box.classList.contains("quiet") || mini) drawLine(at, long)   // while nobody sees it, a TV has better things to do
  const mark = watching?.item.marks?.find(m => at >= m.from && at < m.to - 3)   // titles kept from before this existed have none
  $("jump").hidden = !mark || !!room
  box.classList.toggle("offer", !!mark && !room && at - mark.from < 10)   // at first it also shows by itself, without the controls
  getAhead(at, long)
  // With nothing behind the credits, the button goes on to the next episode.
  const last = mark?.kind === "credits" && long - mark.to < 20 ? upcoming()?.known : undefined
  if (mark) { $("jump").textContent = last ? "Next episode" : SKIP_SAYS[mark.kind]; $("jump").onclick = last ? () => playThis(last) : () => seekTo(mark.to) }
  // Once for each, so going back into one shows it.
  if (mark && mark !== passed && (mark.kind === "credits" ? prefs.skipCredits : prefs.skipIntro) && !room && !dragging && !video.paused && !video.seeking) { passed = mark; seekTo(mark.to) }
}
function state() {
  const still = room ? !roomGoing() : video.paused
  label("toggle", still ? "play" : "pause", still ? "Play" : "Pause")
  const text = prefs.pauseText && still && !room && video.readyState && !trailer && watching?.item.overview || ""
  $("story").hidden = !text; $("story").textContent = text
  const silent = video.muted || !video.volume
  label("mute", silent ? "muted" : "sound", silent ? "Unmute" : "Mute")
  volume.value = String(silent ? 0 : video.volume); volume.style.setProperty("--at", volume.value)
  wake()
}
for (const e of ["timeupdate", "durationchange", "seeking", "emptied"]) video.addEventListener(e, draw)
for (const e of ["play", "pause", "volumechange", "emptied"]) video.addEventListener(e, state)
for (const e of ["waiting", "seeking", "loadstart"]) video.addEventListener(e, () => box.classList.add("busy"))
for (const e of ["playing", "canplay", "seeked", "emptied", "error"]) video.addEventListener(e, () => box.classList.remove("busy"))
// ---------- volume, and the menus at the end of the bar
function quietly() { if (!video.volume) video.volume = 1; else video.muted = !video.muted }
video.volume = Math.min(1, Math.max(0, +(store.get("volume") ?? 1))) || 1
volume.oninput = () => { const to = volume.value; video.muted = false; video.volume = +to; if (+to) store.set("volume", to) }   // read first: with the apps' own player, unmuting puts the slider back at once
volume.onchange = () => volume.blur()

type Choice = {title: string, sub?: string, on?: boolean, act: () => unknown}
function pop(title: string, choices: Choice[]) {
  // Part of the player, not on top of the page: Android's in-app browser doesn't show that in full screen.
  const menu = paper(title, group(...choices.map(c => el("button", {type: "button", ariaPressed: c.on === undefined ? null : String(c.on), onclick: () => { menu.close(); c.act() }},
    el("span", {}, el("b", {}, c.title), ...(c.sub ? [el("small", {}, c.sub)] : [])), ...(c.on ? [icon("check")] : [])))))
  menu.classList.add("pop"); box.append(menu); menu.show(); menu.addEventListener("close", wake); wake()
  const on = menu.querySelector<HTMLElement>("[aria-pressed=true]")
  on?.focus(); on?.scrollIntoView({block: "center"})
}
/** Goes on from the same moment with another soundtrack, other subtitles or another quality. */
async function change(tracks: Partial<Tracks> = {}) {
  const r = room, was = watching, still = video.paused && video.readyState > 0   // one that is still loading is about to play
  if (r?.is && !r.club) return openPlayer(r.is.title, {room: r.me.room}, roomPlace()).then(follow).catch(playerFail)
  if (!was) return
  if (!r) rememberTracks(was.item, tracks)
  await openPlayer(titleOf(was.item), {...was.source, ...tracks}, r ? roomPlace() : whereNow(), was.item).catch(playerFail)
  if (still && !r) video.pause()
}
const heardNow = () => { const i = watching?.item; return i?.audio.find(t => t.id === watching!.source.audio) ?? i?.audio.find(t => t.default) ?? i?.audio[0] }
const readNow = () => watching?.item.subs.find(t => t.id === watching!.source.sub)
const chaptersNow = () => { const all = watching?.item.chapters ?? []; return all.length > 1 ? all.map((c, n) => ({...c, title: c.title || `Chapter ${n + 1}`})) : [] }
// ---------- subtitles from online, which the media server finds and adds
const finders = new Set<string>()   // servers where this person may do that
const askFinder = (server: string) => finders.has(server) ? null : api<{may: boolean}>("/api/subs?" + new URLSearchParams({server})).then(({may}) => { if (may) { finders.add(server); dressBar() } }, () => {})
async function lookForSubs(lang?: string): Promise<void> {
  if (!lang) return pop("Find subtitles in", Object.entries(LANGUAGES).map(([code, title]) => ({title, act: () => lookForSubs(code)})))
  const {item} = watching!, {server, id} = item, same = () => watching?.item.server === server && watching.item.id === id
  toast(`Looking for ${LANGUAGES[lang]} subtitles…`)
  try {
    const {found} = await api<{found: {id: string, name: string, from?: string, exact?: boolean, sdh?: boolean}[]}>("/api/subs?" + new URLSearchParams({server, id, lang}))
    if (!same()) return
    document.querySelector(".toast")?.remove()   // it would cover the list
    pop(found.length ? `${LANGUAGES[lang]} subtitles` : `No ${LANGUAGES[lang]} subtitles found`, [...found.map(f => ({title: f.name, sub: [f.exact && "Made for this file", f.sdh && "For the hard of hearing", f.from].filter(Boolean).join(", "), act: () => addSubs(f.id)})),
      {title: "Another language", ...(!found.length && {sub: "Jellyfin and Emby can only look once their owner has set up a subtitle service, such as OpenSubtitles"}), act: () => lookForSubs()}])
  } catch (e) { toast(reason(e)) }
  async function addSubs(found: string) {
    toast("Adding the subtitles…")
    try {
      await api("/api/subs", {server, id, found})
      for (let n = 0; n < 15 && same(); n++) {   // the server takes a moment to read them
        const fresh = await getItem(server, id), had = item.subs.map(t => t.label)
        const added = fresh.subs.find(t => { const at = had.indexOf(t.label); if (at < 0) return true; had.splice(at, 1); return false })
        if (added && same()) {   // on some servers the other tracks get new numbers
          watching = {item: fresh, source: {...watching!.source, audio: like(item.audio, watching!.source.audio, fresh.audio)}}
          return await change({sub: added.id})
        }
        await new Promise(ok => setTimeout(ok, 1000))
      }
      if (same()) toast("The server has them, but doesn't list them yet. Open the title again in a minute.")
    } catch (e) { toast(reason(e)) }
  }
}
// ---------- without borders: the picture fills the screen, unless someone turns that off
let borderless = !/^(off|stretch)$/.test(store.get("borderless") ?? ""), visible = 1   // visible: how much of the film's height is picture. Many wide films have black bars in the file itself
const canZoom = () => own ? !!OWN?.zoom : true
/** How much bigger than whole the picture shows. If more than a third would be lost, such as on a phone held upright, only the bars in the file go. */
function closer(w = video.videoWidth, h = video.videoHeight, W = box.clientWidth, H = box.clientHeight) {
  if (!borderless || !canZoom() || !(w > 0 && h > 0 && W > 0 && H > 0)) return 1
  const across = W / w, down = H / h / visible, less = Math.min(across, down), more = Math.max(across, down)
  return (less / more < 2 / 3 ? less : more) / Math.min(across, H / h)
}
function fit() {
  const b = $("size"); b.hidden = !canZoom(); label("size", "wide", borderless ? "Fit to screen" : "Fill screen"); b.ariaPressed = String(borderless)
  if (own) { if (OWN?.zoom) OWN.set("zoom", closer()) }
  else if (store.get("borderless") === "stretch") { video.style.objectFit = "fill"; video.style.transform = "" }
  else if (TV) video.style.objectFit = closer() > 1.001 ? "cover" : ""   // LG's screen saver comes on over a film that a page made bigger another way
  else { video.style.objectFit = ""; video.style.transform = closer() > 1.001 ? `scale(${closer()})` : "" }
}
for (const e of ["loadedmetadata", "resize"]) video.addEventListener(e, fit)
new ResizeObserver(fit).observe(box)
const shapeTo = (to: string) => { store.set("borderless", to); borderless = to === "on"; fit(); dispatchEvent(new Event("liked")) }
$("size").onclick = () => { shapeTo(borderless ? "off" : "on"); toast(borderless ? "Fill" : "Fit") }

const ACROSS = 40, DOWN = 180
/** How much of the height is picture in a small gray copy of what's playing, or null if it doesn't show: a dark scene, or a logo on black. Bars end in a straight line, so there a whole row lights up at once. */
function pictureIn(gray: Uint8Array | Uint8ClampedArray) {
  const lit = (row: number) => { let n = 0; for (let x = 0; x < ACROSS; x++) if (gray[row * ACROSS + x] > 28) n++; return n }
  let top = 0, end = DOWN - 1
  while (top < DOWN && lit(top) < 2) top++
  while (end > top && lit(end) < 2) end--
  const bar = Math.min(top, DOWN - 1 - end), half = ACROSS / 2
  if (top === DOWN) return null
  if (bar < DOWN * .03) return 1
  if (Math.abs(top - (DOWN - 1 - end)) > 2 || Math.max(lit(top), lit(top + 1)) < half || Math.max(lit(end), lit(end - 1)) < half || bar > DOWN * .2) return null
  return 1 - 2 * bar / DOWN
}
let seen: number[] = [], glanced = 0, blind = false
/** Zooms past bars once three looks agree, and back at once when a later scene is taller. */
function glimpsed(gray: Uint8Array | Uint8ClampedArray) {
  const now = pictureIn(gray)
  if (now === null) return
  if (now > visible + .02) { visible = now; seen = []; return fit() }
  if (seen.length < 3) seen = seen.length && Math.abs(seen[0] - now) > .02 ? [now] : [...seen, now]
  if (seen.length === 3 && now < visible - .02) { visible = Math.max(...seen); fit() }
}
const sketch = Object.assign(document.createElement("canvas"), {width: ACROSS, height: DOWN})
whileOpen(() => {
  if (document.hidden || !borderless || !canZoom() || blind || video.paused || video.seeking || video.readyState < 3 || seen.length === 3 && (visible === 1 || performance.now() - glanced < (own && !EXO ? 15000 : 5000))) return
  glanced = performance.now()
  if (own) return OWN!.set("glimpse", 1)   // it answers as "glimpse", or tells the bars itself
  if (TV) return   // a TV draws films where the page can't look
  try {
    const pen = sketch.getContext("2d", {willReadFrequently: true})!; pen.drawImage(video, 0, 0, ACROSS, DOWN)
    glimpsed(pen.getImageData(0, 0, ACROSS, DOWN).data.filter((_, n) => n % 4 === 1))
  } catch { blind = true }   // straight from another server, a page may show the film but not look at it
}, 1500)
video.addEventListener("emptied", () => { visible = 1; seen = []; blind = false })
const SPEEDS = [.5, .75, 1, 1.25, 1.5, 2]
const MENUS: Record<"audio" | "subs" | "episodes" | "chapters" | "quality" | "more", () => void> = {
  episodes: () => void episodeMenu(),
  audio: () => pop("Audio", [...watching!.item.audio.map(t => ({title: t.label, on: t === heardNow(), act: () => t !== heardNow() && change({audio: t.id})})),
    ...(own && OWN?.late ? [{title: "Sound timing", sub: lateSays("audio"), act: () => lateMenu("audio")}] : [])]),
  subs: () => pop("Subtitles", [{title: "Off", on: !readNow(), act: () => readNow() && change({sub: null})}, ...watching!.item.subs.map(t => ({title: t.label, on: t === readNow(), act: () => t !== readNow() && change({sub: t.id})})),
    ...(seconds().length ? [{title: "Second language", sub: watching!.item.subs.find(t => t.id === watching!.source.second)?.label ?? "Off", act: secondMenu}] : []),
    ...(ownWords() ? [] : [{title: "Size and color", act: () => pop("Size and color", [...WORD_SIZES.map(([v, title]) => ({title, on: (prefs.wordSize ?? 100) === v, act: () => setWords("wordSize", v)})), ...WORD_COLORS.map(([v, title]) => ({title, on: (prefs.wordColor ?? "#ffffff") === v, act: () => setWords("wordColor", v)}))])}]),
    ...(drawing || above || own && OWN?.late && readNow() ? [{title: "Subtitle timing", sub: lateSays("sub"), act: () => lateMenu("sub")}] : []),
    ...(finders.has(watching!.item.server) ? [{title: "Find more online", sub: `${watching!.item.serverName} searches online and adds the one you pick`, act: () => lookForSubs(LANGUAGES[prefs.subs ?? ""] ? prefs.subs : "")}] : [])]),
  chapters: () => { const all = chaptersNow(), now = all.findLast(c => c.at <= video.currentTime + .5); pop("Chapters", all.map(c => ({title: c.title, sub: clock(c.at), on: c === now, act: () => leap(c.at)}))) },
  quality: () => pop("Quality", QUALITY.map(([value, title]) => ({title, sub: QUALITIES[value], on: (prefs.quality || 0) === value, act: () => { if ((prefs.quality || 0) !== value) { setPref("quality", value); change() } }}))),
  more: () => pop("More", [
    ...(room ? [] : [{title: "Speed", sub: speed === 1 ? "Normal" : speed + "×", act: () => pop("Speed", SPEEDS.map(s => ({title: s === 1 ? "Normal" : s + "×", on: speed === s, act: () => { setSpeed(s); if (prefs.keepSpeed) setPref("speed", s); share({do: "rate", to: s}) }})))}]),
    ...(mayNight() ? [{title: "Night mode", sub: prefs.night ? "On" : "Makes loud scenes quieter", act: () => setNight(!prefs.night)}] : []),
    ...(room ? [] : [{title: "Sleep timer", sub: sleepSays(), act: sleepMenu}]),
    {title: "Playback stats", sub: prefs.stats ? "On" : "Off", act: () => { setPref("stats", !prefs.stats); measure() }},
    ...(document.pictureInPictureEnabled && !APP && !OWN ? [{title: "Picture in picture", sub: "A small window on top of everything", act: () => (document.pictureInPictureElement ? document.exitPictureInPicture() : video.requestPictureInPicture()).catch(() => toast("That doesn't work with this video"))}] : []),
    ...(watching && !room && !me?.kids ? [{title: "Watch together", sub: "Start a room for this title", act: () => { const {item, source} = watching!; closePlayer(); together(item, {audio: source.audio ?? null, sub: source.sub ?? null}).catch(e => toast(reason(e))) }}] : []),
    ...(watching?.item.kind === "episode" ? [{title: "Go to show", act: () => { const {item} = watching!; location.hash = itemLink({server: item.server, id: item.poster}) }}] : []),
  ])}
const QUALITIES: Record<number, string> = {0: "Original file, no conversion", 8000: "1080p, 8 Mbps", 4000: "720p, 4 Mbps", 1500: "480p, 1.5 Mbps"}
/** Shows what is chosen now, and leaves out what this title doesn't have. */
function dressBar() {
  const tool = (id: keyof typeof MENUS, name: Icon, about: string, text?: string, off = false) => { const b = $(id) as HTMLButtonElement; b.replaceChildren(icon(name), ...(text ? [el("span", {}, text)] : []), ...(["audio", "subs", "more"].includes(id) ? [el("em", {}, id === "more" ? "Playback" : about)] : [])); b.ariaLabel = b.title = text ? `${about}: ${text}` : about; b.hidden = off; b.onclick = MENUS[id] }
  const i = watching?.item, chapters = chaptersNow()
  tool("audio", "activity", "Audio", heardNow()?.label, !i || !i.audio.length)
  tool("subs", "words", "Subtitles", readNow()?.label ?? "Off", !i || !i.subs.length && !finders.has(i.server))
  tool("episodes", "show", "Episodes", "Episodes", i?.kind !== "episode" || !!room); $("episodes").ariaLabel = $("episodes").title = "Episodes"
  tool("chapters", "chapters", "Chapters", "Chapters", !chapters.length); $("chapters").ariaLabel = $("chapters").title = "Chapters"
  tool("quality", "settings", "Quality", play?.how === "convert" && !prefs.quality ? "Transcode" : QUALITY.find(([v]) => v === (prefs.quality || 0))![1])   // what it is, not only what was asked for
  tool("more", "dots", "More"); drawDevices()
  drawMarks()
}
function drawMarks() {
  const long = Number.isFinite(video.duration) ? video.duration : 0
  $("marks").replaceChildren(...(long ? [...(watching?.item.marks ?? []).map(m => el("i", {className: "part", style: `left:${m.from / long * 100}%;width:${Math.max(0, Math.min(m.to, long) - m.from) / long * 100}%`})),
    ...chaptersNow().filter(c => c.at > 1 && c.at < long).map(c => el("i", {style: `left:${c.at / long * 100}%`}))] : []))
}
video.addEventListener("durationchange", drawMarks)
// Pointing at the line tells which moment and chapter that is.
$("line").addEventListener("pointermove", e => {
  const {left, width} = seek.getBoundingClientRect()
  if (!dragging) peekAt(Math.max(0, Math.min(1, (e.clientX - left - 9) / (width - 18))) * (video.duration || 0))
})
const unpeek = () => { $("peek").hidden = true }
for (const e of ["pointerleave", "pointerup", "pointercancel"]) $("line").addEventListener(e, unpeek)
/** Shows what's at this moment, above that place on the line. */
function peekAt(at: number) {
  const peek = $("peek"), {width} = seek.getBoundingClientRect(), long = video.duration
  if (!Number.isFinite(at) || !at || !(long > 0)) return
  peek.hidden = false; peek.lastElementChild!.textContent = [chaptersNow().findLast(c => c.at <= at)?.title, clock(at)].filter(Boolean).join("  ")
  lookAt(at)
  peek.style.left = Math.max(peek.offsetWidth / 2, Math.min(width - peek.offsetWidth / 2, 9 + at / long * (width - 18))) + "px"
}
// ---------- small pictures of what's there, where the media server made them
type Looks = {every: number, count: number, wide: number, high: number, shape: number}
let strip: {of: Play, is: Looks, images: Map<number, Promise<{url: string, shape: number} | null>>} | null = null, onStrip = -1, resting: number | undefined
async function knowLooks(p: Play) {
  if (strip?.of === p) return
  const is = await api<Looks>(`/play/${p.play}/-/looks`).catch(() => null)   // an older Mizly doesn't know this
  if (play === p && is && is.every > 0) strip = {of: p, is, images: new Map()}
}
function forgetLooks() {
  for (const one of strip?.images.values() ?? []) one.then(i => i && URL.revokeObjectURL(i.url))
  strip = null; onStrip = -1; $("peek").firstElementChild!.removeAttribute("style"); unpeek(); clearTimeout(aim?.timer); aim = null; dragging = false
}
/** One image from the server, which can hold many of them. */
async function lookImage(p: Play, n: number, {wide, high, shape}: Looks) {
  try {
    const r = await fetch(`/play/${p.play}/-/look/${n}`)
    if (!r.ok) return null
    const url = URL.createObjectURL(await r.blob()), img = new Image()
    img.src = url; await img.decode()
    return {url, shape: shape || img.naturalWidth / wide / (img.naturalHeight / high)}
  } catch { return null }
}
function lookAt(at: number) {
  if (!strip) return
  const mine = strip, {is, images, of} = mine, n = Math.min(is.count - 1, Math.floor(at / is.every)), per = is.wide * is.high, image = Math.floor(n / per), place = n % per
  if (n === onStrip) return
  onStrip = n; clearTimeout(resting)
  const get = () => { if (!images.has(image)) images.set(image, lookImage(of, image, is)); return images.get(image)! }
  const draw = () => get().then(got => {
    if (strip !== mine || onStrip !== n) return
    const part = (k: number, all: number) => all > 1 ? k / (all - 1) * 100 : 0, box = $("peek").firstElementChild as HTMLElement
    if (!got) return box.removeAttribute("style")
    box.style.cssText = `display:block;height:0;padding-bottom:${100 / got.shape}%;background-image:url(${got.url});background-size:${is.wide * 100}% ${is.high * 100}%;background-position:${part(place % is.wide, is.wide)}% ${part(Math.floor(place / is.wide), is.high)}%`
  })
  if (images.has(image)) draw(); else resting = setTimeout(draw, 80)   // only where the pointer rests, not everything it passes
}
/** On a TV, left and right first only move along the line while the pictures show where that is. The film follows once the remote rests. */
let aim: {at: number, timer: number} | null = null
function aimed(by: number) {
  if (!TV || room || !strip || !(video.duration > 0)) return false
  const at = Math.max(0, Math.min(video.duration - 1, (aim?.at ?? video.currentTime) + by))
  clearTimeout(aim?.timer)
  aim = {at, timer: setTimeout(() => { aim = null; dragging = false; unpeek(); leap(at) }, 700)}
  dragging = true; seek.value = String(at); draw(); peekAt(at); wake()
  return true
}
document.addEventListener("fullscreenchange", () => { if (!document.fullscreenElement) document.querySelector<HTMLDialogElement>("#player > dialog.pop")?.close(); label("full", document.fullscreenElement ? "small" : "full", document.fullscreenElement ? "Exit full screen" : "Full screen") })

// Whatever a browser forgets to say: a video that moves on isn't waiting.
let moved = 0
video.addEventListener("timeupdate", () => { if (!video.seeking && video.currentTime > moved && video.currentTime - moved < 1) box.classList.remove("busy"); moved = video.currentTime })
seek.oninput = () => { dragging = true; draw(); peekAt(+seek.value); wake() }
seek.onchange = () => { dragging = false; unpeek(); leap(+seek.value); seek.blur() }
label("full", "full", "Full screen"); label("close", "back", "Back"); state()
// The wheel does nothing unless someone chose something. One notch of a mouse is about 100, and a touchpad sends many small ones.
let rolled = 0
box.addEventListener("wheel", e => {
  if (!prefs.wheel || mini || topSheet() || e.ctrlKey || talkBox.contains(e.target as Node)) return
  e.preventDefault(); rolled += e.deltaMode ? e.deltaY * 33 : e.deltaY
  if (Math.abs(rolled) < 60) return
  const up = rolled < 0; rolled = 0
  if (prefs.wheel === "skip") return up ? goAhead() : goBack()
  const to = Math.min(1, Math.max(0, Math.round((video.muted ? 0 : video.volume) * 20 + (up ? 1 : -1)) / 20))
  volume.value = String(to); volume.dispatchEvent(new Event("input"))
}, {passive: false})
$("toggle").onclick = toggle; $("rewind").onclick = goBack; $("forward").onclick = goAhead; $("mute").onclick = quietly; $("full").onclick = screen_
// After a tap, let go of the button, so the space bar plays and pauses instead of pressing it again.
box.addEventListener("click", e => { if (e.target === box) topSheet()?.close(); if (e.detail) (document.activeElement as HTMLElement | null)?.blur() })
for (const e of ["pointermove", "focusin"]) box.addEventListener(e, wake)
// A finger on the picture shows or hides the controls, and twice near a side skips. A mouse click plays or pauses.
let tapped = -1e9, skipped = -1e9, hidden = false
// A finger that stays there plays twice as fast until it lifts.
let holding: number | undefined, rushed = false
const rush = el("div", {className: "rush", ariaHidden: "true", hidden: true}, "2×")
box.append(rush)
function letGo() { clearTimeout(holding); if (!rushed) return false; rushed = false; rush.hidden = true; video.playbackRate = speed; return true }
video.addEventListener("pointerdown", e => {
  hidden = box.classList.contains("quiet")   // a finger that moves a little shows the controls before it lifts
  if (e.pointerType === "touch" && !mini && !room && !together_ && !video.paused) holding = setTimeout(() => { rushed = true; rush.hidden = false; video.playbackRate = 2; box.classList.add("quiet") }, 500)
})
video.addEventListener("pointercancel", letGo)
video.addEventListener("contextmenu", e => { if (rushed) e.preventDefault() })
video.addEventListener("pointerup", e => {
  if (letGo()) return
  if (mini) return grow()
  if (e.pointerType === "mouse") return toggle()
  const now = performance.now(), again = now - tapped < 300, side = e.clientX / innerWidth
  tapped = now
  if (again && (side < .35 || side > .65)) { skipped = now; skip(side < .5 ? -skipsBack() : skipsAhead()); return wake() }
  if (hidden) wake(); else box.classList.add("quiet")
})
video.addEventListener("dblclick", () => { if (!mini && performance.now() - skipped > 500) screen_() })
type Shortcut = "play" | "back" | "ahead" | "full" | "mute" | "stats"
const SHORTCUTS: Record<Shortcut, {title: string, key: string, act: () => unknown}> = {
  play: {title: "Play or pause", key: " ", act: toggle}, back: {get title() { return `Back ${skipsBack()} seconds` }, key: "ArrowLeft", act: goBack}, ahead: {get title() { return `Forward ${skipsAhead()} seconds` }, key: "ArrowRight", act: goAhead},
  full: {title: "Full screen", key: "f", act: screen_}, mute: {title: "Mute", key: "m", act: quietly}, stats: {title: "Playback stats", key: "i", act: () => { setPref("stats", !prefs.stats); measure() }}}
const shortcut = (k: Shortcut) => prefs.keys?.[k] ?? SHORTCUTS[k].key
const presses = (k: Shortcut, key: string) => shortcut(k).toLowerCase() === key.toLowerCase()   // also with Caps Lock on

// How playback is going, for whoever wants to know.
let counted = 0
function measure() {
  const stats = $("stats"), on = !!prefs.stats && !box.hidden && !!play
  stats.hidden = !on; stats.classList.toggle("fades", prefs.statsHide !== false)
  if (!on) return
  const p = play!, [way, ...rest] = ($("how").textContent ?? "").split(", "), about: Stats[number][1] = [["Play method", way], ["Start", rest.find(t => t.endsWith("to start"))?.replace(" to start", "")], ["Comes from", rest.find(t => !t.endsWith("to start"))?.replace(/^from /, "") ?? (way && "through Mizly")], ["Server", watching?.item.serverName]]
  const draw = (all: Stats) => stats.replaceChildren(...all.map(([name, rows]): Stats[number] => [name, [...rows, ...(name === "App" ? about : [])].filter(([, v]) => v || v === 0)]).filter(([, rows]) => rows.length)
    .map(([name, rows]) => el("section", {}, el("b", {}, name), ...rows.map(([label, v]) => el("p", {}, el("span", {}, label + ": "), String(v))))))
  if (own) return draw(aboutOwn())
  const q = video.getVideoPlaybackQuality?.(), at = video.currentTime
  let ahead = 0
  for (let i = 0; i < video.buffered.length; i++) if (video.buffered.start(i) <= at + .1 && video.buffered.end(i) > at) ahead = video.buffered.end(i) - at
  const now = q?.totalVideoFrames ?? 0
  draw([["Video", [["Resolution", video.videoWidth && `${video.videoWidth} × ${video.videoHeight}`]]],
    ["Performance", [["Render FPS", q && Math.max(0, now - counted)], ["Dropped", q?.droppedVideoFrames]]], ["Buffer", [["Ahead", `${ahead.toFixed(0)} s`]]],
    ["App", [["Player", "Browser"], ["Delivery", hls ? "HLS stream" : "Direct file"], ["Reason", p.how === "convert" && (p.cant ? `This browser can't show ${FORMATS[p.cant] ?? p.cant} like this` : p.why)]]]])
  counted = now
}
whileOpen(measure); whileOpen(() => draw(), 15000)   // when it ends moves on while it's paused
// Headset and lock screen buttons do the same as the ones on screen.
for (const [name, act] of [["play", toggle], ["pause", toggle], ["seekbackward", goBack], ["seekforward", goAhead]] as const) try { navigator.mediaSession?.setActionHandler(name, act) } catch {}
addEventListener("keydown", e => {
  if (e.key === "Escape" && !box.hidden && topSheet()?.closest("#player")) { e.preventDefault(); return topSheet()!.close() }
  if (mini && !/^Media/.test(e.key)) return
  if (box.hidden || topSheet() || e.ctrlKey || e.metaKey || e.altKey || e.target === seek || e.target === volume && WAYS[e.key]) return
  const own = (Object.keys(SHORTCUTS) as Shortcut[]).find(k => presses(k, e.key)), always: Record<string, () => unknown> = {MediaPlayPause: toggle, MediaRewind: goBack, MediaFastForward: goAhead, Escape: () => { if (!document.fullscreenElement) $("close").click() }}
  if (KEYS && prefs.arrows && WAYS[e.key]) { e.preventDefault(); wake(); return steer(WAYS[e.key]) }
  if (e.key === " " && (e.target as Element).closest("#player button")) return   // that presses the button
  const act = always[e.key] ?? (own && SHORTCUTS[own].act)
  if (act) { e.preventDefault(); act(); wake() }
})
