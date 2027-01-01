// Listen along, where the film plays: shows a code, and keeps telling Mizly where the film is. Phones that scanned it follow (listen.ts).
let mayListen = false, ears: {key: string, url: string, people: number, off: number, trip: number} | null = null, earsBusy = false, earsAgain = false, earsSay: (() => void) | null = null
type EarsAnswer = {over?: boolean, key: string, url: string, people: number, now: number}
/** Where the film is, at a moment on Mizly's clock. `open` starts it. */
async function tellEars(open?: boolean) {
  if (!watching || !ears && !open) return
  if (earsBusy) { earsAgain = true; return }
  earsBusy = true
  const {server, id} = watching.source, had = ears, at = whereNow(), sent = performance.now()
  try {
    const d = await api<EarsAnswer>("/api/listen", {key: had?.key ?? "", server, id, at, when: had ? sent + had.off : 0, paused: !play || video.paused || video.seeking || video.readyState < 3, rate: speed})
    const got = performance.now(), trip = got - sent
    if (had !== ears) return
    if (d.over) ears = null
    else {
      const better = !had || trip < had.trip * 1.3   // the fastest way there and back says best how far the clocks are apart
      ears = {key: d.key, url: new URL(d.url, location.origin).href, people: d.people, off: better ? d.now - (sent + got) / 2 : had.off, trip: better ? trip : had.trip * 1.05}
      if (!had) earsAgain = true   // now with the right clock
    }
    earsSay?.()
  } catch (e) { if (open) throw e } finally {
    earsBusy = false
    if (earsAgain) { earsAgain = false; void tellEars() }
  }
}
function endEars() {
  if (!ears) return
  const {key} = ears; ears = null; earsSay?.()
  api("/api/listen", {key, over: true}).catch(() => {})
}
for (const e of ["play", "pause", "playing", "waiting", "seeking", "seeked", "ratechange"]) video.addEventListener(e, () => { if (ears && !(room && e === "ratechange")) void tellEars() })   // a room changes the speed a little all the time
setInterval(() => void tellEars(), 3000)
async function earsMenu() {
  try { if (!ears) await tellEars(true) } catch (e) { return toast(reason(e)) }
  if (!ears || !watching) return
  const many = el("p", {role: "status"}), menu = paper("Listen on a phone", qrCode(ears.url),
    el("p", {}, alone() ? "Scan this with a phone on the same Wi-Fi. It only plays the audio." : "Scan this with a phone. It only plays the audio."),
    many, el("button", {type: "button", onclick: () => { endEars(); menu.close() }}, "Stop"))
  earsSay = () => { if (!ears) return menu.close(); many.textContent = ears.people ? plural(ears.people, "phone is listening", "phones are listening") : "No phone is listening yet" }
  earsSay(); menu.classList.add("pop", "scanning"); box.append(menu); menu.show(); menu.addEventListener("close", () => { earsSay = null; wake() }); wake()
  menu.querySelector<HTMLElement>(":scope>button")!.focus()
}
