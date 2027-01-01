// Home on a TV: the upper half tells about the poster that the remote is on, and its row slides along below.
const front = el("section", {className: "front", ariaHidden: "true"}), cardOf = new WeakMap<Element, Card>(), details = new Map<string, Promise<Item>>()
let frontFor = "", frontWait: number | undefined
function tellAbout(i: Card) {
  const at = i.server + "/" + i.id
  if (at === frontFor && front.hasChildNodes()) return
  frontFor = at; clearTimeout(frontWait)
  frontWait = setTimeout(async () => {   // not for every poster that somebody only passes
    if (details.size > 80) details.clear()
    const asked = details.get(at) ?? getItem(i.server, i.id); details.set(at, asked)
    const item = await asked.catch(() => { details.delete(at); return null }), img = item && await scene(item)
    if (!item || at !== frontFor) return
    const now = el("div", {}, ...(img ? [img] : []), words(item)), before = [...front.children]
    front.append(now); tint(img || undefined); setTimeout(() => { for (const old of before) old.remove() }, 500)
  }, 200)
}
if (TV) main.addEventListener("focusin", e => { const i = cardOf.get(e.target as Element); if (i && front.isConnected) tellAbout(i) })
/** Brings a row below that half, and the poster in it to the left. */
function settle(a: HTMLElement) {
  const row = a.closest<HTMLElement>(".row"), behavior = calm.matches ? "auto" : "smooth"
  a.closest("section")?.scrollIntoView({block: "start", behavior})
  row?.scrollBy({left: a.getBoundingClientRect().left - row.getBoundingClientRect().left - parseFloat(getComputedStyle(row).paddingLeft), behavior})
}
