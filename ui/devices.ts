// Your own screens. Each open Mizly says what it plays; any of them can start, stop and steer the others.
// Screens that play the same thing form a group: play, pause and skipping reach all of them, and they keep in step.
type Kind_ = "tv" | "phone" | "tablet" | "computer"
type Playing = {server: string, id: string, title: string, poster: string, at: number, length: number, paused: boolean, rate: number, volume: number, quality: number,
  audio: string | null, sub: string | null, sounds: [string, string][], texts: [string, string][], group: string, lead: boolean}
type Device = {id: string, name: string, kind: Kind_, state?: Playing, age: number, heard: number}
type Order = {do: "open", from: string, state: Playing} | {do: "play", at: number} | {do: "pause", at: number} | {do: "seek", at: number} | {do: "rate" | "volume" | "quality", to: number} | {do: "tracks", audio?: string | null, sub?: string | null} | {do: "stop"}

const SCREEN: Kind_ = TV ? "tv" : /Mobi/.test(navigator.userAgent) ? "phone" : /Android|iPad/.test(navigator.userAgent) || /Mac/.test(navigator.userAgent) && navigator.maxTouchPoints > 1 ? "tablet" : "computer"
const usualName = () => {
  const on = navigator.userAgent, os = /Windows/.test(on) ? "Windows" : /iPhone/.test(on) ? "iPhone" : /iPad/.test(on) ? "iPad" : /Mac/.test(on) ? "Mac" : /Android/.test(on) ? "Android" : "Linux"
  if (TV) return "TV"
  if (APP) return SCREEN === "phone" ? "Phone" : "Tablet"
  return `${DESKTOP ? "Desktop app" : /Edg\//.test(on) ? "Edge" : /Firefox\//.test(on) ? "Firefox" : /Chrome\//.test(on) ? "Chrome" : "Safari"} on ${os}`
}
const thisDevice = (() => {
  let kept: {id?: string, name?: string} = {}
  try { kept = JSON.parse(store.get("device")!) ?? {} } catch {}
  const mine = {id: kept.id ?? Array.from(crypto.getRandomValues(new Uint32Array(4)), n => n.toString(36)).join("-"), name: kept.name ?? ""}
  store.set("device", JSON.stringify(mine))
  return mine
})()
/** What someone called this device: here, or in its own settings, which only an app can read. */
const calledName = () => thisDevice.name || (window as {mizlyDevice?: string}).mizlyDevice?.slice(0, 40) || ""
const deviceName = () => calledName() || usualName()
function renameDevice(name: string) { thisDevice.name = name.trim().slice(0, 40); store.set("device", JSON.stringify(thisDevice)); line_?.abort(); line_ = null; connectDevices() }

let devices: Device[] = [], line_: AbortController | null = null, speed = 1, together_ = "", leading = false   // together_: the group this screen plays in
const others = () => devices.filter(d => d.id !== thisDevice.id)
const placeOf = (d: Device) => { const s = d.state!; return Math.min(s.length || Infinity, s.at + (s.paused ? 0 : (d.age + performance.now() - d.heard) / 1000 * s.rate)) }
const partners = () => together_ ? others().filter(d => d.state?.group === together_) : []
const tellTo = (to: Device[], order: Order) => to.length ? api(alone() ? "/api/cast/do" : "/api/devices/do", {to: to.map(d => d.id), order}).catch(e => toast(reason(e))) : null
/** What someone does here, the other screens of the group do too. */
const share = (order: Order) => { settled = performance.now() + 2500; if (!room) tellTo(partners(), order) }
let settled = 0   // until then the others may still be on their way to the same place

// ---------- staying in touch
async function connectDevices() {
  if (line_ || !me || alone()) return
  const mine = line_ = new AbortController()
  for (let wait = 1000; mine === line_; wait = Math.min(wait * 2, 30000)) {
    try {
      const answer = await fetch("/api/devices/events", {method: "POST", signal: mine.signal, headers: {"Content-Type": "application/json"}, body: JSON.stringify({id: thisDevice.id, name: deviceName(), kind: SCREEN})})
      if (answer.status === 401) { line_ = null; return }
      if (!answer.ok) throw Error("HTTP " + answer.status)
      const lines = answer.body!.pipeThrough(new TextDecoderStream()).getReader()
      told = ""; say()
      for (let text = ""; ;) {
        const {done, value} = await lines.read()
        if (done || mine !== line_) break
        text += value; wait = 1000
        const whole = text.split("\n"); text = whole.pop()!
        for (const one of whole) if (one) {
          const news: {devices?: Device[], orders?: Order[] | null, replaced?: boolean} = JSON.parse(one)
          if (news.replaced) { line_ = null; devices = []; drawDevices(); return }   // another tab of this browser is the one now
          devices = news.devices!.map(d => ({...d, age: d.age ?? 0, heard: performance.now()}))
          for (const o of news.orders ?? []) obey(o).catch(e => toast(reason(e)))
          drawDevices()
        }
      }
    } catch {}
    if (mine === line_) { devices = []; drawDevices(); await new Promise(ok => setTimeout(ok, wait)) }
  }
}
for (const e of ["visibilitychange", "focus"]) (e === "focus" ? window : document).addEventListener(e, () => { if (!document.hidden) connectDevices() })

function playingNow(): Playing | null {
  if (!watching || box.hidden || room) return null
  const {item: i, source} = watching, list = (all: Track[], most: number) => all.slice(0, most).map(t => [t.id, t.label.slice(0, 60)] as [string, string])
  return {server: i.server, id: i.id, title: titleOf(i), poster: i.poster, at: whereNow(), length: Number.isFinite(video.duration) ? video.duration : i.length, paused: video.paused && video.readyState > 0, rate: speed,
    volume: video.muted ? 0 : video.volume, quality: prefs.quality || 0, audio: heardNow()?.id ?? null, sub: source.sub ?? null, sounds: list(i.audio, 20), texts: list(i.subs, 60), group: together_, lead: leading}
}
let told = "", saying: number | undefined, saidAt = 0
/** Tells the others what plays here. Often enough to follow, and at once when something changes. */
function say(soon = 120) {
  clearTimeout(saying)
  saying = setTimeout(() => {
    const now = playingNow(), key = JSON.stringify(now && {...now, at: now.paused ? now.at : 0})
    if (!line_ || key === told && (!now || now.paused || performance.now() - saidAt < (others().length ? 4000 : 60000))) return
    told = key; saidAt = performance.now()
    api("/api/devices/state", {id: thisDevice.id, state: now}).catch(() => { told = "" })
  }, soon)
}
for (const e of ["playing", "pause", "volumechange", "durationchange", "emptied"]) video.addEventListener(e, () => say())
video.addEventListener("seeked", () => { told = ""; say() })
whileOpen(() => say(0))

// ---------- doing what another screen asks
/** What to play here of what played there. This screen may take another file of the title, where the same languages have other numbers. */
function sourceOn(i: Item, s: Playing): Source {
  const same = (mine: Track[], theirs: [string, string][], id: string | null) => id && (mine.find(t => t.id === id) ?? mine.find(t => t.label.slice(0, 60) === theirs.find(([x]) => x === id)?.[1]))?.id || null
  return {server: s.server, id: s.id, audio: same(i.audio, s.sounds, s.audio), sub: same(i.subs, s.texts, s.sub), ...(i.version && {file: i.version})}
}
async function obey(o: Order) {
  if (o.do === "open") {
    const start = async () => {
      const {state: s} = o, i = await getItem(s.server, s.id)
      if (room) location.hash = "#/item/" + s.server + "/" + encodeURIComponent(s.id)
      topSheet()?.close()
      together_ = s.group; leading = false; setSpeed(s.rate)
      await openPlayer(titleOf(i), sourceOn(i, s), s.at, i).catch(playerFail)
      if (s.paused) video.pause(); else setTimeout(() => { if (video.paused && together_ === s.group && video.readyState > 2) toast("Press play to start here") }, 1500)   // some browsers want a click first
    }
    if (SCREEN !== "phone" && SCREEN !== "tablet") return start()
    const ask = sheet("Play here?", el("p", {}, `${o.state.title}, from ${o.from}`), el("div", {className: "acts"}, el("button", {className: "main", onclick: () => { ask.close(); start().catch(playerFail) }}, icon("play"), "Play here"), el("button", {onclick: () => ask.close()}, "Not now")))
    setTimeout(() => ask.close(), 60000)
    return
  }
  if (box.hidden || room) return
  settled = performance.now() + 2500
  if (o.do === "stop") return closePlayer()
  if (o.do === "volume") { video.muted = false; video.volume = Math.max(0, Math.min(1, o.to)) }
  else if (o.do === "rate") setSpeed(o.to)
  else if (o.do === "quality") { if (QUALITY.some(([q]) => q === o.to)) { setPref("quality", o.to); await change() } }
  else if (o.do === "tracks") await change({...(o.audio !== undefined && {audio: o.audio}), ...(o.sub !== undefined && {sub: o.sub})})
  else if ("at" in o) {
    stay()
    if (o.do === "play") video.play().catch(() => toast("Press play to start here"))
    if (o.do === "pause") video.pause()
    if (o.do === "seek" || Math.abs(video.currentTime - o.at) > (o.do === "pause" ? .3 : 1.5)) video.currentTime = Math.min(o.at, video.duration || o.at)
  }
  told = ""; say()
}
function setSpeed(to: number) { speed = Math.max(.25, Math.min(4, to || 1)); video.defaultPlaybackRate = video.playbackRate = speed; draw(); say() }

// Everyone in a group follows one of them, by running a little faster or slower where that's enough.
let leapt = -1e9
whileOpen(() => {
  if (!together_ || performance.now() < settled || room || video.paused || video.seeking || video.readyState < 3) return
  const group = [...partners(), ...devices.filter(d => d.id === thisDevice.id)].sort((a, b) => Number(b.state?.lead ?? false) - Number(a.state?.lead ?? false) || (a.id < b.id ? -1 : 1)), first = group[0]
  if (!first || first.id === thisDevice.id || !first.state || first.state.paused) { if (video.playbackRate !== speed) video.playbackRate = speed; return }
  const off = placeOf(first) - video.currentTime, gap = Math.abs(off)
  if (gap > 2.5) { if (performance.now() - leapt > 8000) { leapt = performance.now(); video.currentTime = placeOf(first) + .3 } return }
  const run = gap < .1 ? speed : speed * (1 + Math.sign(off) * Math.min(.06, Math.max(.015, gap / 8)))
  if (Math.abs(video.playbackRate - run) > .004) video.playbackRate = run
})

// ---------- the Devices menu in the player
const icons: Record<Kind_, Icon> = {tv: "show", phone: "phone", tablet: "phone", computer: "server"}
/** Starts what plays here on other screens too. This one goes on until it's switched off. */
function startOn(to: Device[]) {
  if (!to.length) return
  if (!together_) { together_ = Array.from(crypto.getRandomValues(new Uint32Array(2)), n => n.toString(36)).join(""); leading = true }
  const state = playingNow()
  if (state) tellTo(to, {do: "open", from: deviceName(), state: {...state, lead: false}})
  const asked = to.filter(d => d.kind === "phone" || d.kind === "tablet")
  if (asked.length) toast(`${asked.map(d => d.name).join(" and ")} asks first`)
  say()
}
function devicesMenu() {
  const list = el("div", {className: "group"}), more = el("div", {className: "form"}), menu = paper("Devices", list, more)
  const wanted = new Set<string>()   // switched on, but not playing yet
  let drawn = ""
  const redraw = () => {
    if (!menu.isConnected) return
    const all = others(), on = (d: Device) => d.state?.group === together_ && !!together_, groups = prefs.groups ?? []
    for (const d of all) if (on(d)) wanted.delete(d.id)
    const key = JSON.stringify([all.map(d => [d.id, d.name, d.state?.title, on(d)]), [...wanted], groups, together_])
    if (key === drawn) return
    drawn = key
    const row = (d: {name: string, kind: Kind_}, sub: string, checked: boolean, flip: (on: boolean) => void) => { const r = option(d.name, sub, el("input", {type: "checkbox", role: "switch", checked, onchange: e => flip(e.target.checked)})); r.prepend(el("i", {className: "pic"}, icon(icons[d.kind]))); return r }
    const idle = all.filter(d => d.kind === "tv" && !d.state && !wanted.has(d.id)), here = all.filter(on), start = (to: Device[]) => { to.forEach(d => { wanted.add(d.id); setTimeout(() => { wanted.delete(d.id); redraw() }, 25000) }); startOn(to); redraw() }
    list.replaceChildren(row({name: deviceName(), kind: SCREEN}, "This device", true, () => { menu.close(); closePlayer(); drawDevices() }),
      ...all.map(d => row(d, on(d) ? "Playing in sync" : wanted.has(d.id) ? "Starting…" : d.state ? `Playing ${d.state.title}` : "Ready", on(d) || wanted.has(d.id), yes => { if (yes) start([d]); else { wanted.delete(d.id); tellTo([d], {do: "stop"}) } })))
    more.replaceChildren(
      ...(idle.length && all.filter(d => d.kind === "tv").length > 1 ? [el("button", {type: "button", className: "main", onclick: () => start(idle)}, "Play on all TVs")] : []),
      ...groups.map((g, n) => el("div", {className: "pair"}, el("button", {type: "button", onclick: () => start(all.filter(d => g.ids.includes(d.id) && !on(d)))}, icon("people"), g.name),
        el("button", {type: "button", className: "round", ariaLabel: `Forget ${g.name}`, title: `Forget ${g.name}`, onclick: () => { setPref("groups", groups.filter((_, k) => k !== n)); redraw() }}, icon("close")))),
      ...(here.length > 1 && !groups.some(g => g.ids.length === here.length && here.every(d => g.ids.includes(d.id))) ? [el("button", {type: "button", onclick: () => {
        const name = field("Name of this group", {placeholder: "Downstairs", maxLength: 40}), save = form([name], "Save", async () => { setPref("groups", [...groups, {name: name.input.value.trim() || "Group", ids: here.map(d => d.id)}]); redraw() })
        more.replaceChildren(save); name.input.focus()
      }}, icon("plus"), "Save as a group")] : []))
  }
  redrawMenu = redraw
  menu.classList.add("pop"); box.append(menu); menu.show(); menu.addEventListener("close", () => { redrawMenu = null; wake() }); wake(); redraw()
}
let redrawMenu: (() => void) | null = null

// ---------- Mizly Control: a remote for what plays elsewhere
let remote: {device: string, box: HTMLDialogElement, fresh(): void} | null = null
const elsewhere = () => others().filter(d => d.state)
function drawDevices() {
  const button = $("devices"), playing = elsewhere(), control = $("control")
  button.hidden = !!room || !(mayCast ? watching : others().length)
  button.replaceChildren(icon("cast"), ...(partners().length ? [el("span", {}, `${partners().length + 1} screens`)] : [])); button.ariaLabel = button.title = mayCast ? "Play on a TV" : "Devices"
  control.hidden = TV || !playing.length || !!remote
  if (playing.length) control.replaceChildren(icon("cast"), el("span", {}, el("b", {}, playing[0].state!.title), el("small", {}, playing.length > 1 ? `Playing on ${playing.length} screens` : `Playing on ${playing[0].name}`)))
  redrawMenu?.(); remote?.fresh()
}
function openRemote(first?: string) {
  const body = el("div", {className: "remote"}), sheet_ = sheet("Mizly Control", body)
  sheet_.classList.add("wide")
  let id = first ?? elsewhere()[0]?.id, drawn = "", update = () => {}
  const now = () => elsewhere().find(d => d.id === id) ?? elsewhere()[0]
  const fresh = () => {
    const d = now()
    if (!d) return sheet_.close()
    id = d.id
    const s = d.state!, all = elsewhere(), group = all.filter(x => x === d || s.group && x.state!.group === s.group), key = JSON.stringify([id, s.id, s.sounds, s.texts, all.map(x => [x.id, x.name, x.state!.group])])
    if (key !== drawn) { drawn = key; build(d, group, all) }
    update()
  }
  const build = (d: Device, group: Device[], all: Device[]) => {
    const s = d.state!, name = group.map(x => x.name).join(", ")
    const where = () => now() ?? d, state = () => where().state ?? s, mates = () => { const g = state().group; return elsewhere().filter(x => x.id === id || g && x.state!.group === g) }
    const go = (order: Order) => { tellTo(mates(), order); const at = "at" in order ? order.at : undefined; for (const x of mates()) { if (at !== undefined) { x.state!.at = at; x.age = 0; x.heard = performance.now() } if (order.do === "play" || order.do === "pause") x.state!.paused = order.do === "pause" } update() }
    let dragging = false
    const line = el("input", {type: "range", min: 0, max: Math.max(1, s.length), step: 1, ariaLabel: "Position", oninput: () => { dragging = true; clocks() }, onchange: () => { dragging = false; go({do: "seek", at: +line.value}); line.blur() }})
    const loud = el("input", {type: "range", min: 0, max: 1, step: .02, ariaLabel: "Volume", onchange: () => { tellTo([where()], {do: "volume", to: +loud.value}); loud.blur() }})
    const at = el("span"), left = el("span"), button = el("button", {type: "button", className: "round main big", onclick: () => go({do: state().paused ? "play" : "pause", at: placeOf(where())})})
    // The intro and the credits can be skipped from here too.
    let marks: Item["marks"] = [], mark: Item["marks"][number] | undefined
    getItem(s.server, s.id).then(i => { marks = i.marks ?? []; update() }, () => {})
    const skip = el("button", {type: "button", className: "main", hidden: true, onclick: () => mark && go({do: "seek", at: mark.to})}, "Skip intro")
    const jump = (by: number) => go({do: "seek", at: Math.max(0, Math.min(state().length || Infinity, placeOf(where()) + by))})
    const pick = (label: string, choices: [string | number, string][], value: () => string | number, act: (v: string) => void) => { const c: HTMLSelectElement = el("select", {className: "set", ariaLabel: label, onchange: (): void => act(c.value)}, ...choices.map(([v, text]) => el("option", {value: v}, text))); return {row: option(label, "", c), show: () => { if (document.activeElement !== c) c.value = String(value()) }} }
    const picks = [...(mayCast ? [] : [pick("Speed", SPEEDS.map(v => [v, v === 1 ? "Normal" : v + "×"]), () => state().rate, v => go({do: "rate", to: +v}))]), pick("Quality", QUALITY, () => state().quality, v => tellTo([where()], {do: "quality", to: +v})),
      ...(s.sounds.length > 1 ? [pick("Audio", s.sounds, () => state().audio ?? "", v => tellTo([where()], {do: "tracks", audio: v}))] : []), ...(s.texts.length ? [pick("Subtitles", [["", "Off"], ...s.texts], () => state().sub ?? "", v => tellTo([where()], {do: "tracks", sub: v || null}))] : [])]
    const clocks = () => { const p = dragging ? +line.value : placeOf(where()); if (!dragging) line.value = String(p); at.textContent = clock(p); left.textContent = "-" + clock(Math.max(0, state().length - p)); line.style.setProperty("--at", String(state().length ? p / state().length : 0)) }
    update = () => { clocks(); const p = placeOf(where()); mark = marks.find(m => p >= m.from && p < m.to - 3); skip.hidden = !mark; if (mark) skip.textContent = SKIP_SAYS[mark.kind]; const still = state().paused; button.replaceChildren(icon(still ? "play" : "pause")); button.ariaLabel = still ? "Play" : "Pause"; if (document.activeElement !== loud) loud.value = String(state().volume); loud.style.setProperty("--at", loud.value); picks.forEach(p => p.show()) }
    body.replaceChildren(
      ...(all.length > group.length ? [el("div", {className: "tabs"}, ...all.filter((x, n) => !x.state!.group || all.findIndex(y => y.state!.group === x.state!.group) === n).map(x => el("button", {type: "button", ariaPressed: String(group.includes(x)), onclick: () => { id = x.id; fresh() }}, x.name)))] : []),
      el("div", {className: "now"}, el("img", {alt: "", src: picture(s.server, s.poster)}), el("div", {}, el("h3", {}, s.title), el("p", {}, `On ${name}`))),
      el("div", {className: "scrub"}, line, el("div", {}, at, left)), skip,
      el("div", {className: "keys"}, el("button", {type: "button", className: "round", ariaLabel: `Back ${skipsBack()} seconds`, onclick: () => jump(-skipsBack())}, skipIcon(-skipsBack())), button, el("button", {type: "button", className: "round", ariaLabel: `Forward ${skipsAhead()} seconds`, onclick: () => jump(skipsAhead())}, skipIcon(skipsAhead()))),
      el("label", {className: "loud"}, icon("sound"), loud), group_(...picks.map(p => p.row)),
      el("div", {className: "acts"}, el("button", {type: "button", onclick: () => { const x = where(), moved = mates(); sheet_.close(); obeyHere({...x.state!, at: placeOf(x), group: "", lead: false}).then(() => tellTo(moved, {do: "stop"})).catch(playerFail) }}, icon("phone"), "Move here"), el("button", {type: "button", onclick: () => { tellTo(mates(), {do: "stop"}) }}, "Stop")))
  }
  const tick = setInterval(() => update(), 500)
  remote = {device: id!, box: sheet_, fresh}
  sheet_.addEventListener("close", () => { clearInterval(tick); remote = null; drawDevices() })
  $("control").hidden = true; fresh()
}
const group_ = (...rows: Node[]) => el("div", {className: "group"}, ...rows)
async function obeyHere(s: Playing) {
  const i = await getItem(s.server, s.id)
  together_ = ""; leading = false; setSpeed(s.rate)
  await openPlayer(titleOf(i), sourceOn(i, s), s.at, i)
}
$("control").onclick = () => openRemote()
$("devices").onclick = () => mayCast ? castMenu() : devicesMenu()
