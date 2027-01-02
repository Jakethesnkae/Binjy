// Home on a TV: the upper half tells about the poster that the remote is on, and its row slides along below.
const front = el("section", {className: "front", ariaHidden: "true"}), cardOf = new WeakMap<Element, Card>()
let frontFor = "", frontWait: number | undefined
function tellAbout(i: Card) {
  const at = i.server + "/" + i.id
  if (at === frontFor && front.hasChildNodes()) return
  frontFor = at; clearTimeout(frontWait)
  frontWait = setTimeout(async () => {   // not for every poster that somebody only passes
    const item = await soonItem(i.server, i.id, i.kind).catch(() => null), img = item && await scene(item)
    if (!item || at !== frontFor) return
    const now = el("div", {}, ...(img ? [img] : []), words(item)), before = [...front.children]
    front.append(now); tint(img || undefined, true); setTimeout(() => { for (const old of before) old.remove() }, 500)
  }, 200)
}
// With a mouse, a title is asked for while somebody points at its poster, so it's often there before the click.
let pointed: number | undefined
main.addEventListener("pointerover", e => {
  clearTimeout(pointed)
  const a = e.pointerType === "mouse" ? posterAt(e) : null, i = a && cardOf.get(a)
  if (a && !TV) dressPoster(a)
  if (i) pointed = setTimeout(() => getReady(i), 100)
})
// And how it will play, while they point at the Play button on it.
main.addEventListener("pointerover", e => {
  const go = (e.target as Element).closest(".go-now"), i = go && cardOf.get(go.closest(".card")!)
  if (i && $("player").hidden) soonItem(i.server, i.id, i.kind, 15e3).then(x => { if (go.matches(":hover")) prepare({server: x.server, id: x.id, ...usualTracks(x)}, early(x.resume)) }, () => {})
})
// What's in the menu is asked for while somebody is on their way to it.
const onTheWay = (e: Event) => {
  const [, name, server, id] = (e.target as Element).closest<HTMLAnchorElement>("a")?.hash.split("/") ?? []
  if (name === "watchlist") soon("/api/watchlist").catch(() => {})
  if (name !== "lib" || !home) return
  const all = myLibraries(), lib = all.find(l => l.server === server && l.id === decodeURIComponent(id ?? "")) ?? all[0], mine = lib && sameName(all).find(g => g.includes(lib))
  if (mine) { genresOf(mine).catch(() => {}); readLibraries(mine, looks.get(lib.kind + " " + libraryName(lib)) ?? {sort: "", genre: "", unseen: false}).read().catch(() => {}) }
}
for (const how of ["pointerover", "pointerdown", "focusin"]) $("side").addEventListener(how, onTheWay)
if (TV) document.addEventListener("focusin", e => {   // the rows above theirs make room
  if (!front.isConnected) return
  const here = (e.target as Element).closest("main > section")
  for (const s of main.querySelectorAll(":scope > section:not(.front)")) s.classList.toggle("past", !!here && !!(s.compareDocumentPosition(here) & Node.DOCUMENT_POSITION_FOLLOWING))
})
if (TV) main.addEventListener("focusin", e => { const i = cardOf.get(e.target as Element); if (i && front.isConnected) tellAbout(i) })
/** Brings a row below that half, and the poster in it to the left. */
function settle(a: HTMLElement) {
  const row = a.closest<HTMLElement>(".row"), behavior = calm.matches ? "auto" : "smooth"
  a.closest("section")?.scrollIntoView({block: "start", behavior})
  row?.scrollBy({left: a.getBoundingClientRect().left - row.getBoundingClientRect().left - parseFloat(getComputedStyle(row).paddingLeft), behavior})
}
