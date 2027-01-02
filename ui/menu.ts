// What people can do with a title besides playing it: the menu behind a poster, and the buttons on a title's own page.
type Deed = "watched" | "unwatched" | "forget" | "rate" | "save" | "unsave"
const news = new Map<string, Partial<Card>>()   // what they watched or marked since this page was opened, for posters that were drawn before
let onMarked: ((id: string, seen: boolean) => void) | null = null   // lets the page underneath show it
/** Tells every server that has the title. The ones known already must hear it; others are looked for afterwards. A season comes with all its copies. */
async function tellServers(i: Card, what: Deed, stars = 0) {
  const tell = (items: {server: string, id: string}[]) => api("/api/mark", {what, stars, items: items.map(({server, id}) => ({server, id}))})
  await tell([i, ...(i.also ?? [])])
  if (what === "watched" || what === "unwatched") for (const {id} of [i, ...(i.also ?? [])]) news.set(id, {seen: what === "watched", percent: 0})
  store.set("home", "")   // the page as it was kept shows the old state
  if (what === "watched" || what === "unwatched") onMarked?.(i.id, what === "watched")
  if (!i.also) getItem(i.server, i.id).then(copiesOf).then(others => others.length && tell(others)).catch(() => {})
}
const DONE: Record<Deed, string> = {watched: "Marked as watched", unwatched: "Marked as unwatched", forget: "Removed from Continue Watching", rate: "Rating saved", save: "On your watchlist", unsave: "Removed from your watchlist"}
/** Does it and says so. Gives whether it worked. */
const AGAIN: Partial<Record<Deed, Deed>> = {watched: "unwatched", unwatched: "watched", save: "unsave", unsave: "save"}
/** Takes it back, for who pressed the wrong one. */
const undone = (i: Card, what: Deed) => tellServers(i, what).then(() => {
  const here = [...main.querySelectorAll<HTMLElement>(".card")].filter(a => cardOf.get(a)?.id === i.id)
  here.forEach(heardNews); if (!here.length && document.body.dataset.page !== "item" || what === "save" || what === "unsave") void route()   // it's not on this page anymore
}, e => toast(reason(e)))
const marked = (i: Card, what: Deed, stars?: number) => tellServers(i, what, stars).then(() => { const back = AGAIN[what]; toast(DONE[what], back && (() => undone(i, back))); return true }, e => { toast(reason(e)); return false })
const rating = (n: number) => `${n} of 5 stars`

/** The menu for a title. `done` hears what changed. On the title's own page (`whole`), playing it has buttons already. */
function titleMenu(i: Card, {done, whole, resumable}: {done?(what: Deed): void, whole?: Item, resumable?: boolean} = {}) {
  const full = whole ? Promise.resolve(whole) : getItem(i.server, i.id)
  const act = (name: Icon, title: string, does: () => unknown, sub?: string) => line({lead: pic(name), title, sub, onclick: () => { box.close(); does() }})
  const deed = (name: Icon, title: string, what: Deed) => act(name, title, async () => { if (await marked(i, what)) done?.(what) })
  const using = (does: (w: Item) => unknown) => () => full.then(does).catch(e => toast(reason(e)))
  const play = (at?: number) => using(w => openPlayer(titleOf(w), {server: w.server, id: w.id, ...usualTracks(w)}, at ?? early(w.resume), w).catch(playerFail))
  const it = i.kind === "show" ? "show " : "", season = i.code.match(/^S(\d+)/)?.[1], show = itemLink({server: i.server, id: i.poster})
  const resume = act("play", i.percent ? "Resume" : "Play", play())
  const list = group(
    ...(whole ? [] : i.kind === "show" ? [act("show", "See episodes", () => { location.hash = itemLink(i) })]
      : [resume, ...(i.percent ? [act("again", "Restart", play(0))] : []), ...(me?.kids ? [] : [act("people", hosting ? "Pick for the room" : "Watch together", using(w => together(w, usualTracks(w))))])]),
    ...(i.kind === "episode" && !location.hash.startsWith(show) ? [act("show", "Go to show", () => { location.hash = show }), ...(season ? [act("library", "Go to season " + season, () => { location.hash = show + "/" + season })] : [])] : []),
    ...(resumable ? [deed("close", "Remove from Continue Watching", "forget")] : []),
    deed("check", `Mark ${it}as watched`, "watched"), deed("unseen", `Mark ${it}as unwatched`, "unwatched"))
  list.classList.add("menu")
  const box: HTMLDialogElement = sheet(i.title, ...(i.code || i.sub ? [facts(i.code.replace(" ", ", "), i.sub)] : []), list)
  full.then(w => {
    if (w.resume && w.length > w.resume) resume.querySelector("span")!.append(el("small", {}, `${Math.ceil((w.length - w.resume) / 60)} min left`))
    if (store.get("watchlist") && w.kind !== "episode") isSaved(w).then(on => list.append(act("bookmark", on ? "Remove from watchlist" : "Add to watchlist", () => marked(w, on ? "unsave" : "save"))))
    if (w.rating !== undefined) list.append(act("star", "Rate", () => rate(w), w.rating ? rating(w.rating) : undefined))
    if (w.file) list.append(act("about", "File info", () => fileInfo(w)))
  }).catch(() => {})
}
function rate(i: Item, done = () => {}) {
  const give = (n: number) => async () => { box.close(); if (await marked(i, "rate", n)) { i.rating = n; done() } }
  const box: HTMLDialogElement = sheet("Rate " + i.title, el("div", {className: "stars"}, ...[1, 2, 3, 4, 5].map(n => el("button", {type: "button", className: n <= Math.round(i.rating ?? 0) ? "on" : "", ariaLabel: n === 1 ? "1 star" : n + " stars", onclick: give(n)}, icon("star")))),
    ...(i.rating ? [el("button", {type: "button", onclick: give(0)}, "Remove my rating")] : []))
}
const VIDEO: Record<string, string> = {h264: "H.264", avc: "H.264", hevc: "H.265", h265: "H.265", av1: "AV1", vp9: "VP9", vc1: "VC-1", mpeg2video: "MPEG-2", mpeg4: "MPEG-4"}
const sharpness = (w: number, h: number) => w > 2600 || h > 1500 ? "4K" : w > 1500 || h > 900 ? "1080p" : w > 1100 || h > 650 ? "720p" : h ? h + "p" : ""
function videoOf({file: f}: Item) {
  const kind = f ? [f.video && (VIDEO[f.video.toLowerCase()] ?? f.video.toUpperCase()), f.range].filter(Boolean).join(", ") : ""
  return f ? [sharpness(f.width, f.height), kind && `(${kind})`].filter(Boolean).join(" ") : ""
}
function fileInfo(i: Item) {
  const f = i.file!, size = f.size >= 1e9 ? (f.size / 1e9).toFixed(1) + " GB" : f.size ? Math.round(f.size / 1e6) + " MB" : ""
  const rows: [string, string | false][] = [["Video", videoOf(i)], ["Picture size", !!f.width && `${f.width} × ${f.height}`], ["Audio", i.audio.map(t => t.label).join(", ")], ["Subtitles", i.subs.map(t => t.label).join(", ")],
    ["Bitrate", !!f.kbps && (f.kbps / 1000).toFixed(1) + " Mbps"], ["File", [f.container.toUpperCase(), size].filter(Boolean).join(", ")], ["Server", i.serverName]]
  sheet("File info", el("p", {}, titleOf(i)), group(...rows.filter(([, said]) => said).map(([title, said]) => line({title, sub: said || ""}))))
}

// A title's menu opens when its poster is held or right-clicked, or with the dots on it. A long list has thousands of posters, so the page listens once for all of them.
const drawOf = new WeakMap<Element, (i: Card) => HTMLElement>()
function withMenu(a: HTMLElement, i: Card, draw: (i: Card) => HTMLElement) { cardOf.set(a, i); drawOf.set(a, draw); return a }
const posterAt = (e: Event) => { const a = (e.target as Element).closest<HTMLElement>(".card"); return a && drawOf.has(a) ? a : null }
/** The poster shows what changed. */
function again(a: HTMLElement, now: Partial<Card>) {
  const i = {...cardOf.get(a)!, ...now}, old = a.querySelector(".art")!, next = drawOf.get(a)!(i)
  cardOf.set(a, i); next.append(...old.querySelectorAll(".dots, .go-now")); old.replaceWith(next)
}
/** What was watched or marked since this poster was drawn. */
const heardNews = (a: HTMLElement) => { const now = news.get(cardOf.get(a)?.id ?? ""); if (now) again(a, now) }
function openMenu(a: HTMLElement) {
  if (document.querySelector("dialog[open]")) return
  const row = a.closest("section[aria-label='Continue Watching']")
  titleMenu(cardOf.get(a)!, {resumable: !!row, done: what => {
    if (what !== "forget" && !(what === "watched" && row)) return again(a, {seen: what === "watched", percent: 0})
    const beside = (a.nextElementSibling ?? a.previousElementSibling) as HTMLElement | null
    a.remove(); beside ? beside.focus({preventScroll: true}) : row?.remove()   // no title of a row without anything in it
  }})
}
/** The buttons on a poster, which only a mouse can reach. They come when it does. */
function dressPoster(a: HTMLElement) {
  const i = cardOf.get(a)!, on = (name: Icon, className: string, says: string) => el("button", {type: "button", className: "round " + className, tabIndex: -1, ariaLabel: says + i.title}, icon(name))
  if (!a.querySelector(".dots")) a.querySelector(".art")!.append(...(i.kind === "show" ? [] : [on("play", "go-now", "Play ")]), on("dots", "dots", "More for "))
}
document.addEventListener("click", e => {
  const a = posterAt(e), i = a && cardOf.get(a), on = e.target as Element
  if (!a || !i) return
  if (!on.closest(".dots, .go-now")) { clicked = i; return }
  e.preventDefault()
  if (on.closest(".dots")) return openMenu(a)
  soonItem(i.server, i.id, i.kind, 15e3).then(x => openPlayer(titleOf(x), {server: x.server, id: x.id, ...usualTracks(x)}, early(x.resume), x)).catch(playerFail)
})
document.addEventListener("contextmenu", e => { const a = posterAt(e); if (a) { e.preventDefault(); openMenu(a) } })
{ // iPhones have no event for holding something.
  let timer: number | undefined, held = false
  document.addEventListener("touchstart", e => { const a = posterAt(e); held = false; clearTimeout(timer); if (a) timer = setTimeout(() => { held = true; openMenu(a) }, 600) }, {passive: true})
  for (const e of ["touchmove", "touchcancel"]) document.addEventListener(e, () => clearTimeout(timer), {passive: true})
  document.addEventListener("touchend", e => { clearTimeout(timer); if (held) e.preventDefault(); held = false }, {passive: false})
}
/** A round button with its name below. */
const labelled = (name: Icon, label: string, onclick: () => unknown) => el("button", {type: "button", className: "labelled", onclick}, el("i", {}, icon(name)), el("span", {}, label))
const relabel = (b: HTMLElement, on: boolean, label: string) => { b.classList.toggle("on", on); b.querySelector("span")!.textContent = label }
/** A trailer the media server has plays here. One on YouTube opens there, which a TV can't. */
function trailerTool({server, title, trailer: t}: Item) {
  if (!t || !t.id && TV) return []
  return [labelled("video", "Trailer", () => t.id ? openPlayer(title + "  Trailer", {server, id: t.id, extra: true}).catch(playerFail) : APP ? location.href = t.url! : open(t.url, "_blank", "noopener"))]
}
/** The row of buttons on a title's page. `dress` shows whether it's watched. */
function titleTools(i: Item, ...first: Node[]) {
  const seen: HTMLButtonElement = labelled("check", "", async () => { seen.disabled = true; await marked(i, i.seen ? "unwatched" : "watched"); seen.disabled = false })
  const rated: HTMLButtonElement = labelled("star", "", () => rate(i, stars)), stars = () => relabel(rated, !!i.rating, i.rating ? rating(i.rating) : "Rate")
  const dress = () => relabel(seen, !!i.seen, i.seen ? "Watched" : "Mark as watched")
  dress(); stars()
  return {row: el("div", {className: "labels"}, ...first, ...trailerTool(i), ...(i.kind === "show" ? followTool(i) : keepTool(i)), ...saveTool(i), ...(i.rating === undefined ? [] : [rated]), seen, labelled("dots", "More", () => titleMenu(i, {whole: i}))), dress}
}
/** The files of a title, when there's more than one to choose from. */
function files(i: Item) {
  const all = i.versions ?? [], now = i.version ?? all[0]?.id
  if (all.length < 2) return
  const says = all.map(v => [v.name, !v.name?.includes("" + v.height) && sharpness(v.width, v.height), v.kbps && `${Math.max(1, Math.round(v.kbps / 1000))} Mbps`].filter(Boolean).join("  "))
  return el("select", {ariaLabel: "Video", onchange: e => chooseFile(i, e.target.value)}, ...all.map((v, n) => el("option", {value: v.id, selected: v.id === now}, says[n])))
}
/** What it looks and sounds like. The soundtrack and the subtitles can be chosen when there is a choice. */
function specs(i: Item, audio: HTMLSelectElement, sub: HTMLSelectElement) {
  const row = (name: string, value: Node | string) => value ? [el("label", {className: name.toLowerCase()}, el("span", {}, name), value)] : []
  return el("div", {className: "specs"}, ...row("Video", files(i) ?? (videoOf(i) && el("b", {}, videoOf(i)))), ...row("Audio", i.audio.length > 1 ? audio : i.audio.length ? el("b", {}, i.audio[0].label) : ""), ...row("Subtitles", i.subs.length ? sub : el("b", {}, "None")))
}
/** Directors first, then writers, then who is in it. */
const CREW = ["Director", "Writer"]
const inOrder = (people: NonNullable<Item["people"]>) => [...people].sort((a, b) => crewRank(a) - crewRank(b))
const crewRank = (p: {role: string}) => { const n = CREW.indexOf(p.role); return n < 0 ? CREW.length : n }
/** Who is in it. */
const castRow = (i: Item) => i.people?.length ? [el("section", {className: "cast", ariaLabel: "Cast & Crew"}, el("div", {className: "head"}, el("h2", {}, "Cast & Crew")), el("div", {className: "row"}, ...inOrder(i.people).map(p => {
  const face = el("img", {alt: "", loading: "lazy", referrerPolicy: "no-referrer"})
  if (p.id) showPicture(face, i.server, p.id); else if (p.picture) face.src = p.picture
  face.onerror = () => face.replaceWith(avatar(p.name))
  return el("a", {href: personLink(p.name)}, p.id || p.picture ? face : avatar(p.name), el("b", {}, p.name), el("small", {}, p.role))
})))] : []
