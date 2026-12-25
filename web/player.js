// The player and watch-together rooms. ui.js loads before this and calls openPlayer and joinRoom.
const video = document.getElementById("video")
// ---------- what this browser can do
// Asked once. The media server then sends the file as it is, or copies the picture, instead of converting it.
const CAN = (() => {
  const Source = window.ManagedMediaSource ?? window.MediaSource
  const both = type => video.canPlayType(type) === "probably" && !!Source?.isTypeSupported(type)
  const picture = {"h264-10": "avc1.6e0028", hevc: "hvc1.1.6.L120.90", "hevc-10": "hvc1.2.4.L153.B0", av1: "av01.0.08M.08", vp9: "vp09.00.10.08"}
  const sound = {opus: "opus", flac: "flac", ac3: "ac-3", eac3: "ec-3"}
  const mkv = {h264: "avc1.640028, mp4a.40.2", hevc: "hvc1.1.6.L120.90, mp4a.40.2", av1: "av01.0.08M.08, opus", vp9: "vp09.00.10.08, opus"}
  return [...Object.keys(picture).filter(k => both(`video/mp4; codecs="${picture[k]}"`)), ...Object.keys(sound).filter(k => both(`audio/mp4; codecs="${sound[k]}"`)),
    ...Object.keys(mkv).filter(k => video.canPlayType(`video/x-matroska; codecs="${mkv[k]}"`) === "probably").map(k => "mkv:" + k)]
})()
// iPhones show only the bare video in full screen, so subtitles have to be part of the picture there.
const DRAWS = !!document.fullscreenEnabled && !!window.OffscreenCanvas && !!window.WebAssembly && "requestVideoFrameCallback" in video
const HOW = {original: "Original", copy: "Original picture", convert: "Converted"}

const ask = (source, plain) => api(source.room ? "/api/room/play" : "/api/play", {...source, quality: +prefs.quality || 0, ...(plain ? {} : {can: CAN, draw: DRAWS})})
const forget = p => p && fetch("/api/stop/" + p.play, {method: "POST", keepalive: true}).catch(() => {})

// Settles how a title will play while its page is still being read, so pressing Play starts it at once.
// It only asks: the server doesn't open or convert anything until the player does.
let ready
function prepare(source) {
  unprepare()
  ready = {key: JSON.stringify(source), made: performance.now(), answer: ask(source).catch(() => null)}
}
function unprepare() { ready?.answer.then(forget); ready = null }
function take(source) {
  if (ready?.key !== JSON.stringify(source) || performance.now() - ready.made > 180000) return null
  const {answer} = ready
  ready = null
  return answer
}

// ---------- player
let hls, play, room, pinger, session = 0, drawing, pressed = 0
async function openPlayer(title, source, start = 0) {
  const answer = take(source)
  pressed = performance.now()
  closePlayer()
  box.hidden = false; box.classList.add("busy"); wake(); document.body.classList.add("watching"); $("what").textContent = title; $("people").textContent = ""
  await begin(source, start, false, answer)
  if (!room) video.play().catch(() => {})
}
async function begin(source, start, plain, answer) {
  const mine = session
  const p = await answer ?? await ask(source, plain)
  if (mine !== session) return forget(p)
  play = p
  let retries = 3
  // If the quick way doesn't work on this device, ask once more for a plain conversion that plays everywhere.
  const broken = text => {
    if (mine !== session || play !== p) return
    if (plain) return playerFail(Error(text))
    const at = video.currentTime || start, on = !video.paused || !!video.error || video.readyState < 1   // a failure pauses by itself
    unload(); box.classList.add("busy"); pressed = performance.now()
    begin(source, at, true).then(() => { if (!room && on) video.play().catch(() => {}) }).catch(playerFail)
  }
  p.broken = broken
  video.onerror = () => { if (video.getAttribute("src") && !hls) broken("This browser can't play the video.") }
  if (p.hls && window.Hls?.isSupported()) {
    hls = new Hls({startPosition: start, startFragPrefetch: true, maxBufferLength: 60, maxMaxBufferLength: 120, backBufferLength: 60, manifestLoadingTimeOut: 60000, fragLoadingTimeOut: 60000})
    hls.on(Hls.Events.ERROR, (_, e) => {
      if (!e.fatal) return
      if (e.details === Hls.ErrorDetails.MANIFEST_INCOMPATIBLE_CODECS_ERROR || e.details === Hls.ErrorDetails.BUFFER_ADD_CODEC_ERROR || !retries--) return broken("The video stopped loading. Go back and try again.")
      e.type === Hls.ErrorTypes.MEDIA_ERROR ? hls.recoverMediaError() : hls.startLoad()
    })
    hls.loadSource(p.url); hls.attachMedia(video)
  } else {
    video.src = p.url
    if (start) video.addEventListener("loadedmetadata", () => { if (play === p) video.currentTime = start }, {once: true})
  }
  video.addEventListener("playing", () => {
    if (play === p) $("how").textContent = `${HOW[p.how] ?? ""}, ${((performance.now() - pressed) / 1000).toFixed(1)} s to start`
  }, {once: true})
  if (p.subs) draws(p).catch(e => { console.warn("subtitles", e); if (play === p) broken("The subtitles couldn't be shown.") })
  pinger = setInterval(() => api("/api/ping/" + p.play, {}).catch(() => {}), 30000)
}
// Lets go of the video but stays in the player.
function unload() {
  clearInterval(pinger)
  drawing?.stop(); drawing = null
  hls?.destroy(); hls = null
  video.onerror = null; video.removeAttribute("src"); video.load(); video.playbackRate = 1
  forget(play); play = null; $("how").textContent = ""
}
function closePlayer() {
  session++
  clearTimeout(room?.timer); room = null
  unload(); unprepare()
  box.hidden = true; document.body.classList.remove("watching"); if (document.fullscreenElement) document.exitFullscreen().catch(() => {})
  $("share").hidden = true; $("seats").replaceChildren()
}

// ---------- subtitles, drawn over the video with their own fonts and positions
const LIB = "/lib/jassub-2.5.39/"
async function draws(p) {
  const stopped = new AbortController()
  drawing = {stop() { stopped.abort(); this.pen?.destroy() }}
  const mine = drawing, base = `/play/${p.play}/-/`, get = async path => {
    const r = await fetch(base + path, {signal: stopped.signal})
    if (!r.ok) throw Error("HTTP " + r.status)
    return r
  }
  const [{default: JASSUB}, r] = await Promise.all([import(LIB + "jassub.js"), get("subs")])
  const reader = r.body.pipeThrough(new TextDecoderStream()).getReader()
  let text = "", shown = 0
  const update = async () => {
    const whole = text.slice(0, text.lastIndexOf("\n") + 1)   // never half a line
    if (whole.length === shown || !whole.includes("[Events]")) return
    shown = whole.length
    if (mine.pen) return mine.pen.renderer.setTrack(whole)
    const fonts = await (await get("fonts")).json()
    if (stopped.signal.aborted) return
    mine.pen = new JASSUB({video, subContent: whole, fonts: fonts.map(n => new URL(`${base}font/${n}`, location.href).href), queryFonts: false, defaultFont: "liberation sans",
      availableFonts: {"liberation sans": LIB + "default.woff2"}, workerUrl: LIB + "worker.js", wasmUrl: LIB + "jassub-worker.wasm", modernWasmUrl: LIB + "jassub-worker-modern.wasm",
      wasmWorkerUrl: LIB + "jassub-worker.js", modernWasmWorkerUrl: LIB + "jassub-worker-modern.js"})
    await mine.pen.ready
  }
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
const playerFail = e => { box.classList.remove("busy"); $("people").textContent = e.message; wake() }
$("close").onclick = () => room ? (location.hash = "#/") : closePlayer()
addEventListener("pagehide", closePlayer)
addEventListener("pageshow", e => { if (e.persisted) route() })


// ---------- the player's own controls
const box = $("player"), seek = $("seek")
let hiding, dragging = false
const wake = () => {
  box.classList.remove("quiet"); clearTimeout(hiding)
  hiding = setTimeout(() => { if (!video.paused && !dragging) box.classList.add("quiet") }, 3000)
}
const toggle = () => video.paused ? video.play().catch(() => {}) : video.pause()
const skip = s => { video.currentTime = Math.max(0, Math.min(video.currentTime + s, video.duration || 0)) }
function screen_() {
  if (document.fullscreenElement) return document.exitFullscreen()
  // iPhones only let the video itself go full screen.
  return box.requestFullscreen ? box.requestFullscreen().catch(() => {}) : video.webkitEnterFullscreen?.()
}
const label = (id, name, text) => { $(id).replaceChildren(icon(name)); $(id).ariaLabel = $(id).title = text }
function draw() {
  const at = dragging ? +seek.value : video.currentTime, long = Number.isFinite(video.duration) ? video.duration : 0
  seek.max = long; if (!dragging) seek.value = at
  seek.style.setProperty("--at", long ? at / long * 100 + "%" : "0%")
  seek.setAttribute("aria-valuetext", clock(at))
  $("time").textContent = `${clock(at)} / ${clock(long)}`
}
function state() {
  label("toggle", video.paused ? "play" : "pause", video.paused ? "Play" : "Pause")
  label("mute", video.muted ? "muted" : "sound", video.muted ? "Turn sound on" : "Turn sound off")
  wake()
}
for (const e of ["timeupdate", "durationchange", "seeking", "emptied"]) video.addEventListener(e, draw)
for (const e of ["play", "pause", "volumechange", "emptied"]) video.addEventListener(e, state)
for (const e of ["waiting", "seeking", "loadstart"]) video.addEventListener(e, () => box.classList.add("busy"))
for (const e of ["playing", "canplay", "seeked", "emptied", "error"]) video.addEventListener(e, () => box.classList.remove("busy"))
seek.oninput = () => { dragging = true; draw(); wake() }
seek.onchange = () => { dragging = false; video.currentTime = seek.value; seek.blur() }
label("rewind", "rewind", "Back 10 seconds"); label("forward", "forward", "Forward 10 seconds"); label("full", "full", "Full screen"); label("close", "back", "Back"); state()
$("toggle").onclick = toggle; $("rewind").onclick = () => skip(-10); $("forward").onclick = () => skip(10); $("mute").onclick = () => { video.muted = !video.muted }; $("full").onclick = screen_
// After a tap, let go of the button, so the space bar plays and pauses instead of pressing it again.
box.addEventListener("click", e => { if (e.detail) document.activeElement?.blur() })
for (const e of ["pointermove", "focusin"]) box.addEventListener(e, wake)
// A finger on the picture shows or hides the controls; a mouse click plays or pauses.
video.addEventListener("pointerup", e => { if (e.pointerType === "mouse") toggle(); else if (box.classList.contains("quiet")) wake(); else if (!video.paused) box.classList.add("quiet") })
video.addEventListener("dblclick", screen_)
addEventListener("keydown", e => {
  if (box.hidden || e.ctrlKey || e.metaKey || e.altKey || e.target === seek) return
  const act = {" ": e.target.tagName === "BUTTON" ? null : toggle, k: toggle, ArrowLeft: () => skip(-10), ArrowRight: () => skip(10), f: screen_, m: () => { video.muted = !video.muted }, Escape: () => { if (!document.fullscreenElement) $("close").click() }}[e.key]
  if (act) { e.preventDefault(); act(); wake() }
})

// ---------- watch together
const now = r => r.pos + (r.playing ? (performance.now() - r.at) / 1000 : 0)
async function joinRoom(id, name) {
  const member = crypto.getRandomValues(new Uint32Array(3)).join("")
  const ask = {room: id, member, name}
  const first = await api("/api/room", ask)
  const opening = openPlayer(first.title, {room: id}, first.pos)
  const mine = session
  room = {...first, ask, sent: 0, at: performance.now(), jumped: 0}
  $("share").hidden = false
  await opening
  if (mine === session) sync()
}
// Every reply carries where the room is now; half the round trip is added back.
// shortcut: checks once a second, so a pause can reach others up to a second late; use a push connection if that annoys anyone
async function sync(set) {
  const r = room
  if (!r) return
  clearTimeout(r.timer)
  const n = ++r.sent, began = performance.now()
  try {
    const d = await api("/api/room", {...r.ask, set})
    if (r !== room || n !== r.sent) return   // left, or a newer change is on its way
    const done = performance.now()
    Object.assign(r, d, {at: done - (d.playing ? (done - began) / 2 : 0)})
    $("people").textContent = `${d.members.length} watching`
    const names = d.members.join("\n")
    if (names !== r.names) { r.names = names; $("seats").replaceChildren(...d.members.map(avatar)) }
    follow()
  } catch (e) {
    if (r !== room || n !== r.sent) return
    if (e.status === 404) return playerFail(Error("This room has ended."))
    $("people").textContent = "Reconnecting…"
  }
  r.timer = setTimeout(sync, 1000)
}
function follow() {
  if (video.readyState < 1 || video.seeking) return
  const target = Math.min(now(room), (video.duration || Infinity) - .1), off = target - video.currentTime
  // Conversions need time after a jump, so jump at most every 8 seconds and close small gaps by speed.
  if (Math.abs(off) > (room.playing ? 2 : .5) && performance.now() - room.jumped > (room.playing ? 8000 : 0)) { room.jumped = performance.now(); video.currentTime = target }
  video.playbackRate = room.playing && Math.abs(off) > .3 && Math.abs(off) <= 2 ? (off > 0 ? 1.06 : .94) : 1
  if (room.playing && video.paused && !video.ended) video.play().catch(() => { $("people").textContent = "Press play to join in" })
  if (!room.playing && !video.paused) video.pause()
}
// Only a real difference from the room is the person's doing; following the room also fires these events.
function changed(e) {
  if (!room || document.hidden || video.ended || video.readyState < 1) return
  const playing = !video.paused, jumped = e.type === "seeked" && Math.abs(video.currentTime - now(room)) > 2 && performance.now() - room.jumped > 1500
  if (playing === room.playing && !jumped) return
  Object.assign(room, {playing, pos: video.currentTime, at: performance.now()})
  sync({playing, pos: video.currentTime})
}
for (const e of ["play", "pause", "seeked"]) video.addEventListener(e, changed)
$("share").onclick = async () => {
  if (navigator.share) return navigator.share({title: "Watch together", url: location.href}).catch(() => {})
  try { await navigator.clipboard.writeText(location.href); $("people").textContent = "Invite link copied" } catch { prompt("Send this link", location.href) }
}

