// A TV's remote, in the Android app: arrows move to the nearest thing in that direction.
const WAYS = {ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1]}
const topSheet = () => [...document.querySelectorAll("dialog[open]")].at(-1)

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
const land = () => { if (box.hidden && !topSheet() && document.activeElement === document.body) main.querySelector("form input, .main, .tabs [aria-current], a[href], button")?.focus() }

function steer([x, y]) {
  const from = document.activeElement, within = topSheet() ?? (box.hidden ? document : box)
  if (from === document.body) return within === document ? land() : (within === box ? $("toggle") : within.querySelector("input, .group button, .main, button"))?.focus()
  const a = from.getBoundingClientRect(), rail = n => !!n.closest("#side")
  if (rail(from) && x < 0) return
  let best, least = Infinity
  for (const n of within.querySelectorAll("a[href], button, input, select")) {
    if (n === from || n === seek || n.disabled || !n.checkVisibility()) continue
    const b = n.getBoundingClientRect()
    const along = x ? (x > 0 ? b.left - a.right : a.left - b.right) : y > 0 ? b.top - a.bottom : a.top - b.bottom
    const aside = x ? Math.max(0, b.top - a.bottom, a.top - b.bottom) : Math.max(0, b.left - a.right, a.left - b.right)
    if (along < -8 || (x ? aside && rail(n) === rail(from) : rail(n) !== rail(from))) continue   // sideways stays in its row; up and down stay out of the menu
    const far = along + aside * 2 + (x ? Math.abs(b.top - a.top) : Math.abs(b.left - a.left)) / 10
    if (far < least) { least = far; best = n }
  }
  if (!best) return y && scrollBy({top: y * innerHeight / 2, behavior: "smooth"})
  best.focus({preventScroll: true})
  if (!rail(best)) best.scrollIntoView({block: "center", inline: "center", behavior: calm.matches ? "auto" : "smooth"})
}

if (TV) {
  new MutationObserver(land).observe(main, {childList: true})
  addEventListener("keydown", e => {
    const way = WAYS[e.key], done = () => { e.preventDefault(); e.stopImmediatePropagation() }
    if (!box.hidden) {
      const chosen = !box.classList.contains("quiet") && box.contains(document.activeElement)
      if (!chosen) document.activeElement.blur()
      if (e.key === "Enter" && !chosen) { done(); toggle(); return wake() }
      if (!way || way[0] && !chosen) return   // left and right skip, until a button is chosen
      wake()
    }
    if (!way || way[0] && e.target.matches("input:not([type=checkbox])") && e.target.value) return   // moves in the text, or along the slider
    done(); steer(way)
  }, true)
}
