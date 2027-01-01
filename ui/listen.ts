// The page a phone opens to listen along. It stands alone, without the rest of Mizly, and is in a block because all files share their names.
// The film plays somewhere else. That player says where it is, and this page keeps its sound in step.
{
  type Track_ = {id: string, label: string, lang: string, default: boolean}
  type Where = {title: string, step: number, at: number, when: number, now: number, paused: boolean, rate: number, tracks: Track_[], over?: boolean}
  const at = document.querySelector("#listening .gate")!, [, , key] = location.pathname.split("/"), sound = new Audio()
  const keep = (name: string, to?: string) => { try { if (to !== undefined) localStorage.setItem(name, to); return localStorage.getItem(name) ?? "" } catch { return "" } }
  const me = Array.from(crypto.getRandomValues(new Uint32Array(3)), n => n.toString(36)).join("-"), here = `/listen/${key}/`
  // ---------- words
  const words = new Map<string, string>(), say = (text: string) => words.get(text) ?? text
  const learnWords = async () => {
    const lines = (await (await fetch("/lang.txt")).text()).split("\n"), n = lines[0].split("|").indexOf(navigator.language.slice(0, 2))
    if (n > 0) { document.documentElement.lang = navigator.language.slice(0, 2); for (const l of lines) { const all = l.split("|"); if (all[n]) words.set(all[0], all[n]) } }
  }
  const make = <K extends keyof HTMLElementTagNameMap>(tag: K, with_: object = {}, ...kids: (Node | string)[]) => { const n = Object.assign(document.createElement(tag), with_); n.append(...kids); return n }
  const only = (title: string, text: string) => at.replaceChildren(make("h1", {}, say(title)), make("p", {}, say(text)))
  // ---------- one clock: the fastest of the last few round trips says best how far this phone's is from Mizly's
  const clocks: {trip: number, off: number}[] = []
  const learnClock = async () => {
    const sent = performance.now(), {now} = await (await fetch(here + "now", {cache: "no-store"})).json() as {now: number}, got = performance.now()
    clocks.push({trip: got - sent, off: now - (sent + got) / 2}); if (clocks.length > 12) clocks.shift()
  }
  const theirNow = () => performance.now() + clocks.reduce((a, b) => b.trip < a.trip ? b : a).off

  let is: Where | null = null, hls: Hls | null = null, step = -1, track = "", wants = false, late = Number(keep("listenLate")) || 0   // late: how much later than the film the sound should come, in ms
  let leapt = -1e9, cost = .15, leaping = 0   // cost: about how long a jump takes, so the next one lands further on
  const place = () => is!.at + (is!.paused ? 0 : Math.max(0, theirNow() - is!.when) / 1000 * is!.rate) - late / 1000
  const gap = () => place() - sound.currentTime
  // ---------- following
  function follow() {
    if (!is || !clocks.length || !wants || step !== is.step || sound.readyState < 1) return
    const off = gap()
    if (is.paused) {
      if (!sound.paused) sound.pause()
      if (Math.abs(off) > .1 && !sound.seeking) sound.currentTime = Math.max(0, place())
      return
    }
    if (sound.paused) { sound.play().catch((e: Error) => { if (e.name === "NotAllowedError") { wants = false; draw() } }); return }   // any other reason passes: it's still loading
    if (sound.seeking || sound.readyState < 3) return
    if (leaping) { cost = Math.min(1.5, Math.max(0, cost + gap() * .7)); leaping = 0 }   // what was still missing after the last jump
    // Small gaps close by a slightly different speed, which nobody hears. Big ones need a jump, but not one after another.
    if (Math.abs(off) > .6 && performance.now() - leapt > 2500) { leapt = leaping = performance.now(); sound.currentTime = Math.max(0, place() + cost); return }
    const speed = is.rate * (Math.abs(off) < .02 ? 1 : 1 + Math.sign(off) * Math.min(.06, Math.max(.005, Math.abs(off) / 4)))
    if (Math.abs(sound.playbackRate - speed) > .002) sound.playbackRate = speed
  }
  // ---------- the sound
  const fits = (t: Track_) => { try { return new Intl.Locale(t.lang).language === (keep("listenLang") || navigator.language.slice(0, 2)) } catch { return false } }
  async function load() {
    const mine = step = is!.step
    if (!is!.tracks.some(t => t.id === track)) track = (is!.tracks.find(fits) ?? is!.tracks.find(t => t.default) ?? is!.tracks[0])?.id ?? ""
    const r = await fetch(here + me + "/sound", {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify({audio: track})}), d = await r.json() as {url: string, hls: boolean, error?: string}
    if (mine !== step) return
    if (!r.ok) throw Error(d.error)
    hls?.destroy(); hls = null
    const own = /iPhone|iPad|Macintosh/.test(navigator.userAgent) && !/Chrom/.test(navigator.userAgent)   // Safari goes on with the screen off only when it plays by itself
    if (d.hls && !own && window.Hls?.isSupported()) {
      hls = new Hls({startPosition: Math.max(0, place()), maxBufferLength: 30, backBufferLength: 20})
      const one = hls
      one.on(Hls.Events.ERROR, (_, e) => { if (e.fatal) setTimeout(() => { if (one === hls && mine === step) load().catch(fail) }, 2000) })
      hls.loadSource(d.url); hls.attachMedia(sound)
    } else sound.src = d.url
    draw()
  }
  const fail = (e: unknown) => { const mine = step; setTimeout(() => { if (is && step === mine) load().catch(fail) }, 5000); note.textContent = e instanceof Error && e.message ? say(e.message) : say("The audio couldn't be loaded") }
  sound.preload = "auto"; (sound as HTMLMediaElement & {preservesPitch: boolean}).preservesPitch = true
  for (const e of ["canplay", "seeked", "playing", "loadedmetadata"]) sound.addEventListener(e, follow)
  setInterval(follow, 250); setInterval(() => void learnClock().catch(() => {}), 5000)
  // ---------- the page
  const note = make("p"), go = make("button", {className: "main", type: "button"}), title = make("h1"), tracks = make("div", {className: "group"}), shift = make("input", {type: "range", min: "-600", max: "600", step: "20", value: String(late), ariaLabel: "Sound timing"}), shown = make("b")
  note.setAttribute("role", "status"); title.translate = false
  go.onclick = () => {
    wants = !wants
    if (wants) { sound.play().catch(() => {}); follow() } else sound.pause()   // here, because a phone only lets a tap start sound
    draw()
  }
  shift.oninput = () => { late = +shift.value; keep("listenLate", String(late)); draw(); follow() }
  function draw() {
    if (!is) return
    title.textContent = is.title; go.textContent = say(wants ? "Stop listening" : "Listen")
    note.textContent = say(!wants ? "Connect your headphones first" : is.paused ? "Paused" : "In sync")
    shown.textContent = late ? `${late > 0 ? "+" : "−"}${Math.abs(late / 1000).toFixed(2)} s` : "0 s"
    for (const [i, b] of [...tracks.children].entries()) b.ariaPressed = String(is.tracks[i]?.id === track)
    if ("mediaSession" in navigator) navigator.mediaSession.metadata = new MediaMetadata({title: is.title, artist: "Mizly"})
  }
  function dressTracks() {
    tracks.hidden = is!.tracks.length < 2
    tracks.replaceChildren(...is!.tracks.map(t => make("button", {type: "button", onclick: () => { if (t.id === track) return; track = t.id; try { keep("listenLang", new Intl.Locale(t.lang).language) } catch {}; draw(); load().catch(fail) }}, make("b", {translate: false}, t.label))))
  }
  function heard(d: Where) {
    if (d.over) { is = null; step = -2; hls?.destroy(); sound.pause(); sound.removeAttribute("src"); only("Playback ended", "You can close this page."); return }
    const before = is; is = d
    if (!before) at.replaceChildren(title, go, note, tracks, make("div", {className: "timing"}, make("label", {}, make("b", {}, say("Sound timing")), make("small", {}, say("Adjust this if the audio is early or late"))), make("span", {}, say("Earlier")), shift, make("span", {}, say("Later")), shown))
    if (before?.step !== d.step) { dressTracks(); load().catch(fail) }
    if (!before || before.paused !== d.paused || before.step !== d.step) draw()
    follow()
  }
  async function listen() {
    await learnWords().catch(() => {})
    for (let wait = 500; ; wait = Math.min(wait * 2, 8000)) {
      try {
        if (!clocks.length) for (let n = 0; n < 5; n++) await learnClock()
        const r = await fetch(here + me + "/where", {cache: "no-store"})
        if (r.status === 404) return only("Playback ended", "You can close this page.")
        if (r.status === 429) return only("Too many phones are listening", "Ask someone to stop listening first.")
        const lines = r.body!.pipeThrough(new TextDecoderStream()).getReader()
        for (let text = ""; ;) {
          const {done, value} = await lines.read()
          if (done) break
          text += value; wait = 500
          const all = text.split("\n"); text = all.pop()!
          for (const line of all) if (line) { const d = JSON.parse(line) as Where; heard(d); if (d.over) return }
        }
      } catch {}
      if (is) note.textContent = say("Reconnecting…")
      await new Promise(ok => setTimeout(ok, wait))
    }
  }
  if (key) { Object.assign(window, {listenTest: () => ({gap: is && clocks.length ? gap() : null, at: sound.currentTime, paused: sound.paused, ready: sound.readyState, rate: sound.playbackRate, trip: Math.min(...clocks.map(c => c.trip))})}); void listen() }
}
