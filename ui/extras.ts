// What makes the player nicer to live with: a small one while browsing, a second language, night mode, and trailers in the banner on Home.

// ---------- the film in a corner, while someone looks for the next one. On computers only: phones have their own small window
let mini = false, staySmall = false   // staySmall: the next film starts by itself, so it stays in the corner
const root = document.documentElement
const mayShrink = () => !TV && !APP && !room && !trailer && innerWidth >= 900 && (!own || !!OWN?.corner)
/** With a player of its own, the film is behind the page. So the page gets a hole there. */
function hole() {
  if (!mini || !own) { main.style.clipPath = ""; return void OWN?.corner?.(null) }
  const {left: x, top: y, width: w, height: h} = box.getBoundingClientRect(), W = innerWidth, H = innerHeight
  main.style.clipPath = `path(evenodd, "M0 0H${W}V${H}H0Z M${x} ${y}h${w}v${h}h${-w}z")`
  OWN!.corner!([x / W, y / H, 1 - (x + w) / W, 1 - (y + h) / H])
}
function shrink() {
  if (mini || box.hidden || !mayShrink()) return
  const y = scrollY
  if (document.fullscreenElement) void document.exitFullscreen().catch(() => {})
  mini = true; box.classList.add("tucked"); root.classList.add("tucked"); document.body.classList.remove("watching")
  document.querySelector<HTMLDialogElement>("dialog.pop")?.close()
  main.scrollTop = y; hole(); fit(); smallState(); drawDevices()
}
function grow() {
  if (!mini) return
  const y = main.scrollTop
  mini = false; box.classList.remove("tucked"); root.classList.remove("tucked"); if (!box.hidden) document.body.classList.add("watching")
  hole(); fit(); scrollTo(0, y); wake(); drawDevices()
}
const small = {grow: round("full", "Back to player", () => grow()), toggle: round("pause", "Pause", () => toggle()), close: round("close", "Stop playback", () => closePlayer())}
const smallState = () => { small.toggle.replaceChildren(icon(video.paused ? "play" : "pause")); small.toggle.ariaLabel = small.toggle.title = video.paused ? "Play" : "Pause" }
box.append(el("div", {className: "small"}, small.grow, small.toggle, small.close))
for (const e of ["play", "pause"]) video.addEventListener(e, smallState)
addEventListener("resize", () => { if (mini) innerWidth < 900 ? grow() : hole(); $("shrink").hidden = !mayShrink() })
label("shrink", "float", "Keep browsing"); $("shrink").onclick = shrink

// ---------- a second language, at the top of the picture. The page draws it, whoever shows the film
let above: typeof drawing = null
const seconds = () => watching?.item.subs.filter(t => t.also && t.id !== watching!.source.sub) ?? []
function drawSecond() {
  above?.stop(); above = null
  const id = watching?.source.second
  if (!id || !play) return
  const wait = draws(play, id), mine = above   // letting go of it isn't a failure
  wait.catch(() => { if (mine !== above || watching?.source.second !== id) return; watching.source.second = null; toast("The second language couldn't be read") })
}
const secondMenu = () => pop("Second language", [{title: "Off", on: !watching!.source.second, act: () => setSecond(null)}, ...seconds().map(t => ({title: t.label, on: t.id === watching!.source.second, act: () => setSecond(t.id)}))])
function setSecond(id: string | null) { if (!watching) return; watching.source.second = id; drawSecond() }

// ---------- sound or subtitles that come too early or too late
let timed: string | undefined   // which title the subtitles were moved for
/** In seconds, above 0 for later. How late the sound is comes from the TV or the headphones, so this device remembers it. */
const late = {sub: 0, audio: Number(store.get("soundLate")) || 0}
const LATE = {sub: {title: "Subtitle timing", most: 60, steps: [-1, -.1, .1, 1]}, audio: {title: "Sound timing", most: 5, steps: [-.25, -.05, .05, .25]}}
const lateSays = (what: "sub" | "audio") => { const n = late[what]; return n ? `${Math.abs(n)} s ${n > 0 ? "later" : "earlier"}` : "Default" }
const tellLate = () => { if (OWN?.late) { OWN.set("sub-delay", late.sub); OWN.set("audio-delay", late.audio) } }
function setLate(what: "sub" | "audio", to: number) {
  late[what] = Math.max(-LATE[what].most, Math.min(LATE[what].most, Math.round(to * 100) / 100))
  if (what === "audio") store.set("soundLate", String(late.audio))
  for (const one of [drawing, above]) if (one?.pen) one.pen.timeOffset = -late.sub
  if (own) tellLate()
}
/** Stays open, because nobody gets it right with one press. */
function lateMenu(what: "sub" | "audio", at = 1) {
  const {title, steps} = LATE[what], go = (n: number, to: number) => () => { setLate(what, to); lateMenu(what, n) }
  pop(`${title}: ${lateSays(what)}`, [...steps.map((s, n) => ({title: `${Math.abs(s)} s ${s > 0 ? "later" : "earlier"}`, act: go(n, late[what] + s)})), {title: "Default", on: !late[what], act: go(steps.length, 0)}])
  box.lastElementChild!.querySelectorAll<HTMLElement>("button:not([aria-label])")[at]?.focus()
}

// ---------- night mode: loud scenes get quieter, and quiet ones louder
let sound: {ctx: AudioContext, from: MediaElementAudioSourceNode, squeeze: DynamicsCompressorNode} | null = null   // once the page has taken the sound of its video, it keeps it
const mayNight = () => OWN && (!EXO || own) ? !!OWN.night : !(TV && !APP)
function nightSound() {
  if (own) return void (OWN?.night && OWN.set("night", !!prefs.night))
  if (prefs.night && !sound && mayNight()) {
    const ctx = new AudioContext(), squeeze = ctx.createDynamicsCompressor()   // it makes up for what it takes away by itself
    squeeze.threshold.value = -40; squeeze.knee.value = 12; squeeze.ratio.value = 6; squeeze.attack.value = .005; squeeze.release.value = .25
    squeeze.connect(ctx.destination)
    sound = {ctx, from: ctx.createMediaElementSource(video), squeeze}
  }
  if (!sound) return
  sound.from.disconnect(); sound.from.connect(prefs.night ? sound.squeeze : sound.ctx.destination); void sound.ctx.resume()
}
video.addEventListener("play", () => { void sound?.ctx.resume() })
/** A page only gets to work on sound that comes from Mizly's own address. */
const throughHere = () => !own && (!!prefs.night || !!sound) && mayNight()
async function setNight(on: boolean) {
  setPref("night", on); toast(on ? "Night mode is on" : "Night mode is off")
  if (own || sound || !play) return nightSound()
  await change()
}

// ---------- trailers in the banner on Home, without sound. Only those the media server has itself
async function teaser(stage: HTMLElement, i: Item, on: () => boolean): Promise<boolean> {
  const saves = (navigator as {connection?: {saveData?: boolean, type?: string}}).connection
  if (!i.trailer?.id || TV || prefs.trailers === false || calm.matches || innerWidth < 700 || saves?.saveData || saves?.type === "cellular") return false
  await new Promise(ok => setTimeout(ok, 2500))
  const good = () => on() && stage.isConnected && box.hidden && !document.hidden
  if (!good()) return false
  const p = await api<Play>("/api/play", {server: i.server, id: i.trailer.id, extra: true, device: thisDevice.id, name: calledName(), quality: 0, can: CAN}).catch(() => null)
  if (!p) return false
  const film = el("video", {className: "scene teaser", muted: true, playsInline: true})
  film.setAttribute("aria-hidden", "true")
  let pieces: Hls | null = null
  try {
    const {from} = await whereFrom(p)
    if (!good()) return false
    if (p.hls && (await hlsHere)?.isSupported()) { pieces = new Hls({maxBufferLength: 20}); pieces.loadSource(from); pieces.attachMedia(film) } else film.src = from
    const sure = new Promise<boolean>(ok => { film.onplaying = () => ok(true); film.onerror = () => ok(false); setTimeout(ok, 8000, false) })
    film.play().catch(() => {})
    if (!await sure || !good()) return false
    stage.prepend(film); stage.querySelector("img.scene")?.after(film)
    await new Promise<void>(ok => { const look = setInterval(() => { if (!good() || film.ended || film.currentTime > 90) { clearInterval(look); ok() } }, 250) })
    return true
  } finally {
    film.classList.add("gone"); pieces?.destroy(); film.pause()
    setTimeout(() => { film.removeAttribute("src"); film.load(); film.remove() }, 700)
    void forget(p)
  }
}
