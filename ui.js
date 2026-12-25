const $ = id => document.getElementById(id)
const main = $("main"), video = $("video")
// Titles and errors come from remote servers, so everything goes in as text, never as HTML.
const el = (tag, props = {}, ...kids) => { const n = Object.assign(document.createElement(tag), props); n.append(...kids); return n }
const show = (...kids) => main.replaceChildren(...kids)
const store = {get(k) { try { return localStorage.getItem(k) } catch { return null } }, set(k, v) { try { localStorage.setItem(k, v) } catch {} }}

async function api(path, body) {
  const r = await fetch(path, body && {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body)})
  const d = await r.json()
  if (!r.ok) throw Object.assign(Error(d.error || "Something went wrong"), {status: r.status})
  return d
}

// ---------- browsing
const itemLink = i => `#/item/${i.server}/${encodeURIComponent(i.id)}`
function art(server, id, title) {
  const img = el("img", {className: "art", alt: "", loading: "lazy", src: `/poster?server=${server}&id=${encodeURIComponent(id)}`})
  img.onerror = () => img.replaceWith(el("div", {className: "art"}, title))
  return img
}
const card = i => el("a", {className: "card", href: itemLink(i)}, art(i.server, i.poster, i.title), el("b", {}, i.title), el("small", {}, i.sub || i.serverName))
const problems = errors => [...new Set(errors.map(e => `${e.server}: ${e.error}`))].map(t => el("p", {className: "bad"}, t))

let home
async function loadHome() {
  home = await api("/api/home")
  $("nav").replaceChildren(...[["#/", "Home"], ...home.libraries.map(l => [`#/lib/${l.server}/${encodeURIComponent(l.id)}/${l.kind}`,
    home.libraries.some(o => o !== l && o.title === l.title) ? `${l.title} (${l.serverName})` : l.title]), ["#/activity", "Activity"]]
    .map(([href, text]) => el("a", {href}, text)))
}

const pages = {
  async ""() {
    await loadHome()
    show(...problems(home.errors), ...home.libraries.filter(l => l.recent.length).flatMap(l => [
      el("h2", {}, `Recently added in ${l.title}`, " ", el("small", {}, l.serverName)), el("div", {className: "row"}, ...l.recent.map(card))]))
    if (!main.children.length) show(el("p", {}, "No movie or show libraries found on your servers."))
  },
  async lib(server, id, kind) {
    const lib = home.libraries.find(l => l.server == server && l.id == id)
    const grid = el("div", {className: "grid"}), more = el("button", {}, "Show more")
    let start = 0
    const load = async () => {
      more.disabled = true
      const d = await api(`/api/library?${new URLSearchParams({server, id, kind, start})}`)
      grid.append(...d.items.map(card)); start += d.items.length
      more.disabled = false; more.hidden = !d.more
    }
    more.onclick = () => load().catch(fail)
    await load()
    return () => show(el("h1", {}, lib?.title ?? "Library"), grid, el("div", {className: "acts"}, more))
  },
  async search(q) {
    const d = await api("/api/search?" + new URLSearchParams({q}))
    return () => show(el("h1", {}, `Results for “${q}”`), ...problems(d.errors), d.items.length ? el("div", {className: "grid"}, ...d.items.map(i => card({...i, sub: [i.sub, i.serverName].filter(Boolean).join(" · ")}))) : el("p", {}, "Nothing found."))
  },
  async activity() {
    const d = await api("/api/activity")
    return () => show(el("h1", {}, "Now playing"), ...problems(d.errors), d.items.length ? el("ul", {className: "eps"}, ...d.items.map(p => el("li", {},
      el("b", {}, p.title), el("small", {}, " " + [p.sub, p.paused && "Paused", p.user, p.device, p.serverName].filter(Boolean).join(" · ")),
      el("progress", {max: 100, value: p.percent, ariaLabel: `${p.title} progress`})))) : el("p", {}, "Nobody is watching right now."))
  },
  async item(server, id) {
    const i = await api("/api/item?" + new URLSearchParams({server, id}))
    const body = el("div", {}, el("h1", {}, i.title), el("p", {className: "dim"}, [i.sub, i.serverName].filter(Boolean).join(" · ")))
    if (i.kind === "show") {
      const seasons = Map.groupBy ? Map.groupBy(i.episodes, e => e.season) : i.episodes.reduce((m, e) => m.set(e.season, [...m.get(e.season) ?? [], e]), new Map())
      return () => show(el("div", {className: "detail"}, art(i.server, i.poster, i.title), body), el("p", {}, i.overview),
        ...[...seasons].flatMap(([n, eps]) => [el("h2", {}, n === 0 ? "Specials" : `Season ${n ?? "?"}`), el("ul", {className: "eps"},
          ...eps.map(e => el("li", {}, el("a", {href: itemLink({server, id: e.id})}, `${e.episode ?? "–"}. ${e.title}`))))]))
    }
    const pick = (label, tracks, none) => {
      const s = el("select", {}, ...(none ? [el("option", {value: ""}, "Off")] : []), ...tracks.map(t => el("option", {value: t.id, selected: t.default}, t.label)))
      return tracks.length > (none ? 0 : 1) ? [s, el("label", {}, label, s)] : [s, ""]
    }
    const [audio, audioLabel] = pick("Audio", i.audio), [sub, subLabel] = pick("Subtitles", i.subs, true)
    const choice = () => ({server: +server, id, audio: audio.value || null, sub: sub.value || null})
    const title = [i.title, i.sub].filter(Boolean).join(" · ")
    const play = el("button", {className: "main"}, "Play"), together = el("button", {}, "Watch together")
    play.onclick = () => openPlayer(title, choice()).catch(playerFail)
    together.onclick = async () => {
      together.disabled = true
      try { location.hash = "#/room/" + (await api("/api/room/new", {...choice(), title})).room } catch (e) { fail(e) }
    }
    body.append(el("div", {className: "acts"}, audioLabel, subLabel), el("div", {className: "acts"}, play, together))
    return () => show(el("div", {className: "detail"}, art(i.server, i.poster, i.title), body), el("p", {}, i.overview))
  },
  room(id) {
    // A tap is needed anyway: browsers refuse to start video with sound without one.
    document.body.className = ""; document.querySelector("header").hidden = true
    const name = el("input", {required: true, maxLength: 30, value: store.get("name") ?? "", autocomplete: "nickname"})
    const form = el("form", {className: "gate"}, el("h1", {}, "Watch together"), el("label", {}, "Your name", name), el("button", {className: "main"}, "Join"))
    form.onsubmit = e => { e.preventDefault(); store.set("name", name.value); joinRoom(id, name.value).catch(playerFail) }
    show(form)
  },
}

function login() {
  document.body.className = ""; document.querySelector("header").hidden = true
  const password = el("input", {type: "password", required: true, autocomplete: "current-password"}), note = el("p", {className: "bad", role: "alert"})
  const form = el("form", {className: "gate"}, el("h1", {}, "Watchcloud"), el("label", {}, "Password", password), el("button", {className: "main"}, "Sign in"), note)
  form.onsubmit = async e => {
    e.preventDefault()
    try { await api("/api/login", {password: password.value}); route() } catch (err) { note.textContent = err.message }
  }
  show(form)
}
const fail = e => e.status === 401 ? login() : show(el("p", {className: "bad", role: "alert"}, e.message), el("button", {onclick: route}, "Try again"))

let visit = 0
async function route() {
  const mine = ++visit, [name = "", ...args] = location.hash.slice(2).split("/").map(decodeURIComponent)
  closePlayer()
  if (name === "room") return pages.room(...args)
  show(el("p", {className: "dim"}, "Loading…"))
  try {
    if (!home && name) await loadHome()
    const render = await (pages[name] ?? pages[""])(...args)
    if (mine !== visit) return   // the person already moved on
    render?.()
    document.body.className = "in"; document.querySelector("header").hidden = false
    for (const a of $("nav").children) a.getAttribute("href") === (location.hash || "#/") ? a.setAttribute("aria-current", "page") : a.removeAttribute("aria-current")
    scrollTo(0, 0)
  } catch (e) { if (mine === visit) fail(e) }
}

// ---------- player
let hls, play, room, pinger, session = 0
async function openPlayer(title, source, start = 0) {
  closePlayer()
  const mine = session
  $("player").hidden = false; $("what").textContent = title; $("people").textContent = "Starting…"
  const p = await api("/api/play", source)
  if (mine !== session) return void api("/api/stop", {play: p.play}).catch(() => {})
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
  pinger = setInterval(() => api("/api/ping", {play}).catch(() => {}), 30000)
  if (!room) { $("people").textContent = ""; video.play().catch(() => {}) }
}
function closePlayer() {
  session++
  clearInterval(pinger); clearTimeout(room?.timer); room = null
  hls?.destroy(); hls = null
  video.removeAttribute("src"); video.load(); video.playbackRate = 1
  if (play) fetch("/api/stop", {method: "POST", keepalive: true, headers: {"Content-Type": "application/json"}, body: JSON.stringify({play})}).catch(() => {})
  play = null; $("player").hidden = true; $("share").hidden = true
}
const playerFail = e => { $("people").textContent = e.message }
video.addEventListener("error", () => { if (play && !hls) playerFail(Error("This browser can't play the video.")) })
$("close").onclick = () => room ? (location.hash = "#/") : closePlayer()
addEventListener("pagehide", closePlayer)
addEventListener("pageshow", e => { if (e.persisted) route() })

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
    $("people").textContent = `${d.members.length} watching: ${d.members.join(", ")}`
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
  if (room.playing && video.paused && !video.ended) video.play().catch(() => { $("people").textContent = "Tap the video to join in" })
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
  try { await navigator.clipboard.writeText(location.href); $("share").textContent = "Copied" } catch { prompt("Send this link", location.href) }
}

$("search").onsubmit = e => { e.preventDefault(); const q = e.target.q.value.trim(); if (q) location.hash = "#/search/" + encodeURIComponent(q) }
addEventListener("hashchange", route)
route()
