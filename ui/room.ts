// Watch-together rooms. The server's room says what plays, where, and from when; this page follows it.
// room: this page is in one. hosting: a room this browser made, remembered while its host looks for something to watch.
let hosting: Hosting | null = null
try { hosting = JSON.parse(sessionStorage.getItem("hosting")!) } catch {}
if (hosting?.club) hosting = null   // that one ended with the page
function setHosting(h: Hosting | null) { hosting = h; try { h ? sessionStorage.setItem("hosting", JSON.stringify(h)) : sessionStorage.removeItem("hosting") } catch {} }

// ---------- one clock for everyone
// The fastest of the last few round trips says best how far this device's clock is from the server's.
const clocks: {trip: number, off: number}[] = []
function learnClock(now: number, sent: number) {
  const got = performance.now()
  clocks.push({trip: got - sent, off: now - (sent + got) / 2})
  if (clocks.length > 8) clocks.shift()
}
const serverNow = () => performance.now() + clocks.reduce((a, b) => b.trip < a.trip ? b : a).off
const roomPlace = () => { if (room!.club) return (club!.party.roomPositionMs() ?? 0) / 1000; const r = room!.is!; return r.playing ? r.pos + Math.max(0, serverNow() - r.at) / 1000 : r.pos }
const roomLink = (h: Hosting) => (h.club ? "#/party/" : "#/room/") + h.room
const roomGoing = () => !!room?.is && (room.is.playing || room.is.waiting) && !room.refused

async function act(what: string, more = {}) {
  const r = room, sent = performance.now()
  if (!r) return
  if (r.club) return clubAct(what, more)
  try {
    const is = await api<RoomView>("/api/room/act", {...r.me, do: what, ...more})
    if (r !== room) return
    learnClock(is.now, sent); heard(is)
  } catch (e) { if (r === room && what) toast(reason(e)) }
}
const roomToggle = () => !room?.is ? null : room.refused ? video.play().then(() => { if (room) room.refused = false; club?.party.playerChanged() }).catch(() => {}) : act(room.is.playing || room.is.waiting && room.going ? "pause" : "play")
const roomSeek = (pos: number) => act("seek", {pos})

// ---------- joining and leaving
async function joinRoom(id: string, name: string) {
  leaveRoom()
  const me = {room: id, member: Array.from(crypto.getRandomValues(new Uint32Array(4)), n => n.toString(36)).join("-"), name, host: hosting?.room === id ? hosting.host : ""}
  const r: Room = room = {me, is: null, take: 0, stop: new AbortController()}
  r.beat = setInterval(() => act(""), 5000)   // measures the clock, and catches anything a flaky connection dropped
  r.tick = setInterval(follow, 400)
  for (let wait = 500; r === room; wait = Math.min(wait * 2, 8000)) {
    try {
      const sent = performance.now()
      const answer = await fetch("/api/room/events", {method: "POST", signal: r.stop.signal, headers: {"Content-Type": "application/json"}, body: JSON.stringify(me)})
      if (answer.status === 404) return roomOver()
      if (answer.status === 401) { leaveRoom(); return login() }
      if (!answer.ok) throw Error((await answer.json()).error)
      const lines = answer.body!.pipeThrough(new TextDecoderStream()).getReader()
      for (let text = ""; ;) {
        const {done, value} = await lines.read()
        if (done || r !== room) break
        text += value
        const whole = text.split("\n"); text = whole.pop()!
        for (const line of whole) if (line) { const is: RoomView = JSON.parse(line); if (!clocks.length) learnClock(is.now, sent); heard(is) }
        wait = 500
      }
    } catch (e) { if (r !== room) return }
    if (r === room) { $("people").textContent = "Reconnecting…"; await new Promise(ok => setTimeout(ok, wait)) }
  }
}
function leaveRoom() {
  if (!room) return
  room.stop.abort(); clearInterval(room.beat); clearInterval(room.tick)
  if (room.club) { setDown(); if (!hosting) void shutClub() }
  room = null; clocks.length = 0; forgetTalk()
}
function roomOver(what = "This room has ended", then = "Ask for a new link, or go to your own Mizly.") {
  if (hosting?.room === room?.me.room) setHosting(null)
  leaveRoom(); closePlayer(); frame(false)
  show(el("div", {className: "gate"}, logo(), el("h1", {}, what), el("p", {}, then), el("a", {href: "#/", className: "main"}, "Go to Home")))
}
// The host takes everyone back to the lobby. Anyone else just leaves.
const backToLobby = () => room?.is?.host ? act("lobby") : location.hash = "#/"

// ---------- following
function heard(is: RoomView) {
  const r = room!, was = r.is
  if (was && is.now < was.now) return   // an older answer that took the slow way
  r.is = is
  if (is.key && !r.me.host) { r.me.host = is.key; setHosting({room: r.me.room, host: is.key, name: r.me.name}); toast("The host left, so you're the host now") }
  if (is.step !== was?.step) { r.jumped = 0; r.told = 0 }
  if (is.playing) r.going = true; else if (!is.waiting) r.going = false
  if (!is.started) {
    r.take = 0
    if (!$("player").hidden) { if (r.club) setDown(); closePlayer() }
    r.club ? clubLobby() : lobby()
  } else if (is.take !== r.take) {
    r.take = is.take; r.refused = false; r.going = true
    r.club ? openClubFilm() : openPlayer(is.title, {room: r.me.room}, roomPlace()).catch(playerFail)
  }
  dress(); state(); follow()
  drawWishes(); heardTalk()
}
// Names, notes and who may press what, on top of the player.
function dress() {
  const r = room!, {people, missing, next, host, everyone} = r.is!
  const names = people.map(p => p.name).join("\n")
  if (names !== r.names) { r.names = names; $("seats").replaceChildren(...people.map(p => avatar(p.name))) }
  box.classList.toggle("watcher", !host && !everyone)
  const left = next ? Math.max(0, Math.ceil((next.at - serverNow()) / 1000)) : 0
  $("people").replaceChildren(...(next ? [`Up next in ${left} s: ${next.title}`, ...(host ? [el("button", {onclick: () => act("stay")}, "Stay here")] : [])]
    : [r.refused ? "Press play to join" : missing.length && !(missing.length === 1 && people.length === 1) ? `Waiting for ${missing.join(", ")}` : `${people.length} watching${!host && !everyone ? `. ${people.find(p => p.host)?.name ?? "The host"} has the remote` : ""}`]))
  if (next) wake()
}
const start = () => video.play().then(() => { if (room) room.refused = false }, e => { if (room && e.name === "NotAllowedError") { room.refused = true; dress(); state(); wake() } })
function follow() {
  const r = room, is = r?.is
  if (!r || r.club || !is?.started || !play || video.readyState < 1) return
  if (is.next) dress()
  const ahead = is.at - serverNow()
  if (ahead > 0) { clearTimeout(r.soon); r.soon = setTimeout(follow, ahead) }   // on the moment, not on the next look
  const place = Math.min(roomPlace(), (video.duration || Infinity) - .1), off = place - video.currentTime
  if (is.waiting || !is.playing || ahead > 0) {
    // A change that is still ahead: a pause lets the video run up to it.
    if (!is.waiting && !is.playing && ahead > 0 && !video.paused) return
    if (!video.paused) video.pause()
    video.playbackRate = 1
    if (Math.abs(off) > (is.waiting ? .3 : .06) && !video.seeking && r.jumped !== is.step) { r.jumped = is.step; video.currentTime = place }
    else if (is.waiting && !video.seeking && video.readyState >= 3 && r.told !== is.step) { r.told = is.step; act("ready", {step: is.step}) }
    return
  }
  if (video.ended) return
  if (video.paused && !r.refused) start()
  if (video.seeking) return
  // Small gaps close by a slightly different speed, which nobody hears. Big ones need a jump, but not one after another.
  const gap = Math.abs(off)
  if (gap > 3 && performance.now() - (r.leapt ?? -1e9) > 8000) { r.leapt = performance.now(); video.currentTime = place }
  const speed = gap < .08 ? 1 : 1 + Math.sign(off) * Math.min(.05, Math.max(.01, gap / 10))
  if (Math.abs(video.playbackRate - speed) > .004) video.playbackRate = speed
}
let dry: number | undefined
video.addEventListener("waiting", () => {
  clearTimeout(dry)
  dry = setTimeout(() => { if (room?.is?.playing && !video.seeking && video.readyState < 3 && serverNow() > room.is.at + 1500) act("stall", {step: room.is.step}) }, 1200)
})
video.addEventListener("playing", () => clearTimeout(dry))
for (const e of ["canplay", "seeked", "loadedmetadata"]) video.addEventListener(e, () => room && follow())

// ---------- the next episode, chosen by the host's own browser
video.addEventListener("ended", () => { if (!room?.club) roomNext() })
async function roomNext() {
  const r = room
  if (!r?.is?.host || r.is.next || !hosting?.show || !hosting.server) return
  const {server, show, id} = hosting
  try {
    const {episodes} = await getItem(server, show), n = episodes.findIndex(e => e.id === id)
    if (n >= 0 && episodes[n + 1] && r === room) await pickFor(await getItem(server, episodes[n + 1].id), null, 10)
  } catch (e) { toast("The next episode couldn't be found") }
}
const roomPick = (i: Item, tracks?: Tracks | null) => ({server: i.server, id: i.id, poster: i.poster, title: [i.title, i.code, i.sub].filter(Boolean).join("  "), ...(tracks ?? usualTracks(i))})
async function pickFor(i: Item, tracks?: Tracks | null, delay = 0) {
  if (!hosting) return
  if (hosting.club) await clubPick(i, tracks, delay)
  else await api("/api/room/pick", {...roomPick(i, tracks), room: hosting.room, host: hosting.host, delay})
  setHosting({...hosting, server: i.server, id: i.id, show: i.kind === "episode" ? i.poster : null})
}
// The "Watch together" button: makes a room, or brings the title to the one that is already open.
async function together(i: Item, tracks?: Tracks) {
  if (hosting) try { await pickFor(i, tracks); location.hash = roomLink(hosting); return } catch { setHosting(null) }
  if (alone()) return makeClub(i, tracks)
  let made: {room: string, host: string}
  try { made = await api("/api/room/new", roomPick(i, tracks)) } catch (e) { if (e instanceof Failure && e.status! < 500) throw e; return makeClub(i, tracks) }   // Mizly can't make one now, so it becomes one with a code
  setHosting({...made, name: me!.name, server: i.server, id: i.id, show: i.kind === "episode" ? i.poster : null})
  location.hash = "#/room/" + made.room
}

// ---------- the lobby
function lobby() {
  const r = room!, {title, poster, people, host, everyone} = r.is!, id = r.me.room, me = people.find(p => p.you)!
  const ready = people.filter(p => !p.host && p.ready).length, guests = people.filter(p => !p.host).length
  const key = JSON.stringify([title, poster, people, everyone])
  if (r.drawn === key && main.querySelector(".lobby")) return
  r.drawn = key; frame(false)
  const pic = (size: string) => `/api/room/${id}/picture?size=${size}&of=${encodeURIComponent(poster)}`
  const img = el("img", {className: "scene", alt: "", src: pic("wide")})
  img.onload = () => tint(img)
  img.onerror = () => { img.onerror = () => img.remove(); img.classList.add("soft"); img.src = pic("") }
  const old = main.querySelector<HTMLImageElement>(".lobby .scene")
  show(el("section", {className: "hero lobby"}, old?.src.includes("of=" + encodeURIComponent(poster)) ? old : img, el("div", {className: "words"}, el("h1", {}, title),
    el("p", {className: "about"}, el("span", {}, host ? guests ? `${ready} of ${guests} ${guests === 1 ? "guest is" : "guests are"} ready` : "Invite someone, then start when everyone is here." : `Starts when ${people.find(p => p.host)?.name ?? "the host"} presses Start.`)),
    el("div", {className: "acts"}, host ? el("button", {className: "main", onclick: () => act("start")}, icon("play"), "Start") : el("button", {className: me.ready ? "" : "main", ariaPressed: String(me.ready), onclick: () => act("ready", {on: !me.ready})}, me.ready ? "Not ready yet" : "I'm ready"),
      el("button", {onclick: invite}, icon("link"), "Invite"), ...(host ? [el("a", {className: "plain", href: "#/"}, "Choose something else"), el("button", {onclick: withCode}, "Use a room code")] : [])))),
    el("section", {className: "crowd"}, el("h2", {}, people.length === 1 ? "Just you so far" : `${people.length} here`), group(...people.map(p => line({lead: avatar(p.name), title: p.you ? `${p.name} (you)` : p.name, sub: p.host ? "Host" : p.ready ? "Ready" : "Not ready yet"})),
      ...(host ? [option("Everyone can control playback", "Off: only you can play, pause and skip", el("input", {type: "checkbox", role: "switch", checked: everyone, onchange: e => act("everyone", {on: e.target.checked})}))] : []))))
}
/** For friends without an account here: the same title in a room with a code. */
async function withCode() {
  const h = hosting
  if (!h?.server || !h.id) return
  try { const i = await getItem(h.server, h.id); setHosting(null); await makeClub(i) } catch (e) { toast(reason(e)) }
}
async function invite() {
  if (room!.club) return shareCode()
  const url = `${location.origin}/#/room/${room!.me.room}`
  if (navigator.share) return navigator.share({title: "Watch together", url}).catch(() => {})
  try { await navigator.clipboard.writeText(url); toast("Invite link copied") } catch { prompt("Send this link", url) }
}
$("share").onclick = invite
