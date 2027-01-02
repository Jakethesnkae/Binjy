// A TV's remote, in the Android app: arrows move to the nearest thing in that direction.
type Way = [number, number]
const WAYS: Record<string, Way> = {ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1]}
const topSheet = () => [...document.querySelectorAll<HTMLDialogElement>("dialog[open]")].at(-1)

// The app's Back key. True if there was something open to close.
function appBack() {
  const sheet = topSheet()
  if (sheet) sheet.close()
  else if (!box.hidden) $("close").click()
  else return false
  if (TV) land()
  return true
}

// Where the arrows start on a page: its first field, or its main button.
const starts = () => [...main.querySelectorAll<HTMLElement>(front.isConnected ? "section .card" : document.body.dataset.page === "lib" && main.querySelector(".grid .card") ? ".grid .card" : LANDS)].find(n => n.checkVisibility() && !n.matches(":disabled") && !(document.body.dataset.page === "connect" && n.closest(".titlebar") && main.querySelector(".group a")))   // one that's there but hidden can't have the remote
const LANDS = "form input, .main, .grid .card, .tabs [aria-current], a[href], button"
let lately_: HTMLElement | null = null   // where they were on this page
const land = () => { if (box.hidden && !topSheet() && document.activeElement === document.body) (lately_?.isConnected && lately_.checkVisibility() ? lately_ : starts())?.focus() }

function steer([x, y]: Way) {
  const from = document.activeElement ?? document.body, within = topSheet() ?? (box.hidden ? document : box)
  if (from === document.body) return within === document ? (land(), document.activeElement === document.body && document.querySelector<HTMLElement>("#side [aria-current], #side a")?.focus()) : (within === box ? $("toggle") : within.querySelector<HTMLElement>("input, .group button, .main, button"))?.focus()
  const a = from.getBoundingClientRect(), rail = (n: Element) => !!n.closest("#side, #you"), onTop = menuOnTop()
  if (rail(from) && (onTop ? y < 0 : x < 0)) return
  if (onTop && rail(from) && y > 0 && within === document) return starts()?.focus()
  let best: HTMLElement | undefined, least = Infinity
  // In a long library only the posters around this one are measured. With a thousand on the page, a press took too long otherwise.
  const shelf_ = from.closest(".blocks") ?? from.closest(".grid"), posters = shelf_ ? [...shelf_.querySelectorAll(".card")] : [], at = posters.indexOf(from), near = new Set(posters.slice(Math.max(0, at - 30), at + 31))
  for (const n of within.querySelectorAll<HTMLElement & {disabled?: boolean}>("a[href], button, input, select, summary")) {
    if (at >= 0 && shelf_!.contains(n) && !near.has(n)) continue
    if (n === from || n === seek || n.id === "brand" || n.disabled || !n.checkVisibility() || front.isConnected && n.closest("main .head")) continue
    const b = n.getBoundingClientRect()
    const along = x ? (x > 0 ? b.left - a.right : a.left - b.right) : y > 0 ? b.top - a.bottom : a.top - b.bottom
    const aside = x ? Math.max(0, b.top - a.bottom, a.top - b.bottom) : Math.max(0, b.left - a.right, a.left - b.right)
    if (along < -8 || (onTop ? x ? aside || rail(n) !== rail(from) : y < 0 && rail(n) && from.getBoundingClientRect().top + scrollY > innerHeight : x ? aside && rail(n) === rail(from) : rail(n) !== rail(from))) continue   // sideways stays in its row; up and down stay out of a menu at the side
    const far = (rail(n) ? 1e5 : 0) + along + aside * 2 + (x ? Math.abs(b.top - a.top) : Math.abs(b.left - a.left)) / 10
    if (far < least) { least = far; best = n }
  }
  const side = x ? main.querySelector<HTMLElement>(".sections [aria-current]") : null   // in Settings: from the sections into the chosen one, and back
  if (side && x > 0 && from.closest(".sections") && !best?.closest(".section")) best = [...main.querySelectorAll<HTMLElement>(".section :is(a, button, input, select)")].find(n => n.checkVisibility())
  if (side && x < 0 && best?.closest(".sections")) best = side
  if (!best) { if (y && !front.isConnected) scrollBy({top: y * innerHeight / 2, behavior: "smooth"}); return }
  if (onTop && rail(best) && !rail(from)) best = document.querySelector<HTMLElement>("#side [aria-current]") ?? best   // into the menu where they are
  best.focus({preventScroll: true})
  if (front.isConnected && best.closest("main section")) return settle(best)
  if (rail(best)) { if (onTop) scrollTo({top: 0, behavior: calm.matches ? "auto" : "smooth"}) } else best.scrollIntoView({block: "center", inline: "center", behavior: calm.matches ? "auto" : "smooth"})
}

if (TV) {
  let pressed: HTMLElement | null = null
  addEventListener("keyup", e => { if (e.key === "Enter") { pressed?.click(); pressed = null } }, true)
  new MutationObserver(land).observe(main, {childList: true})
  main.addEventListener("focusin", e => { lately_ = e.target as HTMLElement })
  document.addEventListener("focusout", () => setTimeout(land, 300))   // what they were on went away, such as a button in a message: the remote is never nowhere
  addEventListener("keydown", e => {
    const at = e.target as HTMLInputElement, way = WAYS[e.key] as Way | undefined, done = () => { e.preventDefault(); e.stopImmediatePropagation() }
    if (!box.hidden) {
      const chosen = !box.classList.contains("quiet") && box.contains(document.activeElement)
      if (!chosen) (document.activeElement as HTMLElement | null)?.blur()
      if (e.key === "Enter" && !chosen) { done(); box.matches(".quiet.offer") ? $("jump").click() : toggle(); return wake() }
      if (!way || way[0] && !chosen) return   // left and right skip, until a button is chosen
      wake()
    }
    if (e.key === "Enter" && box.hidden && at.matches(".card, .eps a")) {   // held down: its menu; let go sooner: opens it
      done()
      if (!e.repeat) pressed = at
      else if (pressed) { pressed = null; at.dispatchEvent(new MouseEvent("contextmenu", {bubbles: true, cancelable: true})) }
      return
    }
    if (e.key === "Enter" && e.repeat) return done()
    if (e.key === "Enter" && at.matches("input[type=checkbox]")) { done(); return at.click() }   // browsers only do this for the space bar
    if (!way || way[0] && at.matches("input:not([type=checkbox])") && at.value) return   // moves in the text, or along the slider
    done(); steer(way)
  }, true)
}
