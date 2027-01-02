// Loads before remote.js, so the button that ends it does nothing else.
// A screensaver for TVs: the artwork of what's on Home, slowly, with the time. Any button brings back what was there.
let touchedAt = performance.now(), saver: {box: HTMLElement, stop(): void} | null = null
const RESTS = 3 * 6e4
if (TV) for (const e of ["keydown", "pointerdown", "pointermove", "wheel", "touchstart"]) addEventListener(e, e => {
  touchedAt = performance.now()
  if (!saver) return
  e.preventDefault(); e.stopImmediatePropagation(); saver.stop()   // it only wakes the screen, and presses nothing
}, {capture: true, passive: false})
for (const e of ["playing", "pause"]) video.addEventListener(e, () => { touchedAt = performance.now() })
function rest() {
  const seen = new Set<string>(), all = (home?.rows ?? []).flatMap(r => r.items).filter(i => { const k = i.server + i.poster; return !seen.has(k) && !!seen.add(k) })
  if (saver || !all.length) return
  for (let n = all.length - 1; n > 0; n--) { const k = Math.floor(Math.random() * (n + 1)); [all[n], all[k]] = [all[k], all[n]] }
  const clock_ = el("time"), name = el("b"), about = el("div", {className: "now_"}, clock_, name), box_ = el("div", {className: "saver", ariaHidden: "true"}, about)
  let at = 0, timer: number | undefined, over = false
  const time = () => { clock_.textContent = new Date().toLocaleTimeString([], {hour: "numeric", minute: "2-digit"}) }, ticking = setInterval(time, 5000)
  const next = async () => {
    for (let tries = 0; tries < all.length && !over; tries++) {
      const i = all[at++ % all.length], img = await scene(i)
      if (over) return
      if (!img || img.classList.contains("soft")) continue
      img.className = "still"; box_.querySelectorAll(".still").forEach(o => { o.classList.add("gone"); setTimeout(() => o.remove(), 2500) })
      box_.prepend(img); name.textContent = i.title; about.dataset.at = String(at % 4)   // it moves around, so nothing burns into the screen
      break
    }
    timer = setTimeout(next, 14000)
  }
  time(); document.body.append(box_); void next()
  saver = {box: box_, stop() { over = true; saver = null; clearInterval(ticking); clearTimeout(timer); box_.remove() }}
}
if (TV) setInterval(() => {
  if (performance.now() - touchedAt > RESTS && prefs.saver !== false && !document.hidden && !saver && !room && (box.hidden || video.paused)) rest()
}, 5000)
