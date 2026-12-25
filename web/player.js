// The player and watch-together rooms. ui.js loads before this and calls openPlayer and joinRoom.
const video = document.getElementById("video")
// ---------- player
let hls, play, room, pinger, session = 0
async function openPlayer(title, source, start = 0) {
  closePlayer()
  const mine = session
  box.hidden = false; box.classList.add("busy"); wake(); document.body.classList.add("watching"); $("what").textContent = title; $("people").textContent = "Starting…"
  const p = await api(source.room ? "/api/room/play" : "/api/play", {...source, quality: +prefs.quality || 0})
  if (mine !== session) return void api("/api/stop/" + p.play, {}).catch(() => {})
  play = p.play
  if (p.hls && window.Hls?.isSupported()) {
    hls = new Hls({startPosition: start, manifestLoadingTimeOut: 60000, fragLoadingTimeOut: 60000})
    let retries = 3
    hls.on(Hls.Events.ERROR, (_, e) => {
      if (!e.fatal) return
      if (!retries--) return playerFail(Error("The video stopped loading. Go back and try again."))
      e.type === Hls.ErrorTypes.MEDIA_ERROR ? hls.recoverMediaError() : hls.startLoad()
    })
    hls.loadSource(p.url); hls.attachMedia(video)
  } else { video.src = p.url; video.addEventListener("loadedmetadata", () => { if (start) video.currentTime = start }, {once: true}) }
  pinger = setInterval(() => api("/api/ping/" + play, {}).catch(() => {}), 30000)
  if (!room) { $("people").textContent = ""; video.play().catch(() => {}) }
}
function closePlayer() {
  session++
  clearInterval(pinger); clearTimeout(room?.timer); room = null
  hls?.destroy(); hls = null
  video.removeAttribute("src"); video.load(); video.playbackRate = 1
  if (play) fetch("/api/stop/" + play, {method: "POST", keepalive: true}).catch(() => {})
  play = null; box.hidden = true; document.body.classList.remove("watching"); if (document.fullscreenElement) document.exitFullscreen().catch(() => {}); $("share").hidden = true; $("seats").replaceChildren()
}
const playerFail = e => { box.classList.remove("busy"); $("people").textContent = e.message; wake() }
video.addEventListener("error", () => { if (play && !hls) playerFail(Error("This browser can't play the video.")) })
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

