// What leads on from a title: others like it, what else someone is in, and the collections and playlists of the media servers.
type Lead = {items: Card[], errors: Problem[]}
const lead = (what: string, more: Record<string, string> = {}) => soon<Lead>("/api/more?" + new URLSearchParams({what, ...more}))
const personLink = (name: string) => "#/person/" + encodeURIComponent(name)

/** A row at the end of a title's page. It comes later, because some servers think long about it. */
function likeRow(i: Item) {
  const place = el("div")
  lead("like", {server: i.server, id: i.id}).then(({items}) => { const all = oneEach(items.filter(isOn)); if (all.length) place.replaceWith(shelf({title: "More like this", serverName: "", items: all} as Shelf, false)) }, () => {})
  return place
}
/** Deleted scenes, interviews and the like. They play right away, and nobody goes on with one later. */
function extrasRow(i: Item) {
  const place = el("div")
  lead("extras", {server: i.server, id: i.id}).then(({items}) => {
    if (!items.length) return
    const all = shelf({title: "Extras", serverName: "", items: []} as unknown as Shelf, false)
    all.querySelector(".row")!.append(...items.map(x => el("button", {type: "button", className: "card wide", onclick: () => openPlayer(`${i.title}  ${x.title}`, {server: i.server, id: x.id, extra: true}).catch(playerFail)}, art({...x, server: i.server}, "still"), el("b", {}, x.title), facts(x.sub))))
    place.replaceWith(all)
  }, () => {})
  return place
}
pages.person = async name => {
  const {items, errors} = await lead("person", {name}), all = oneEach(items.filter(isOn))
  return () => show(el("h1", {}, name), ...troubles(errors), ...(all.length ? [grid(all)] : errors.length ? [] : [el("p", {className: "lead"}, "Nothing else with this person on your servers.")]))
}

// ---------- collections and playlists
type SetKind = "collection" | "playlist"
type OneSet = {title: string, sub: string, of: Card[]}   // of: the same name on several servers is one
const SETS: Record<SetKind, string> = {collection: "Collections", playlist: "Playlists"}
let sets: Partial<Record<SetKind, Promise<OneSet[]>>> = {}
const setsOf = (kind: SetKind) => sets[kind] ??= lead(kind + "s").then(({items}) => {
  const by = new Map<string, OneSet>()
  for (const i of items.filter(isOn)) { const had = by.get(i.title.toLowerCase()); if (had) { had.of.push(i); had.sub = "" } else by.set(i.title.toLowerCase(), {title: i.title, sub: i.sub, of: [i]}) }
  return [...by.values()].sort((a, b) => a.title.localeCompare(b.title, undefined, {numeric: true}))
}).catch(() => { delete sets[kind]; return [] })
const setLink = (kind: SetKind, s: OneSet) => "#/set/" + [kind, s.title, ...s.of.flatMap(i => [i.server, i.id])].map(encodeURIComponent).join("/")
function setCard(kind: SetKind, s: OneSet) {
  const img: HTMLImageElement = el("img", {alt: "", loading: "lazy", src: picture(s.of[0].server, s.of[0].poster), onerror: () => img.replaceWith(el("span", {}, s.title))})
  return el("a", {className: "card", href: setLink(kind, s)}, el("div", {className: "art"}, img), el("b", {}, s.title), facts(s.sub))
}
const someOf = new Set<SetKind>()   // what there was last time, so its tab doesn't come and go while the servers answer
/** Puts them behind the libraries, once it's known that there are any. */
function setTabs(tabs: HTMLElement, now?: SetKind) {
  for (const kind of ["collection", "playlist"] as const) {
    const a = el("a", {href: "#/sets/" + kind}, icon(kind === "collection" ? "library" : "log"), SETS[kind])
    if (kind === now) a.setAttribute("aria-current", "page")
    const place = () => { const after = kind === "collection" && tabs.querySelector("[href='#/sets/playlist']"); after ? after.before(a) : tabs.append(a) }
    if (someOf.has(kind)) place()
    setsOf(kind).then(all => { if (!all.length) { someOf.delete(kind); a.remove() } else { someOf.add(kind); if (!a.isConnected && a.parentNode !== tabs) place() } })
  }
}
pages.sets = async which => {
  const kind: SetKind = which === "playlist" ? which : "collection"
  sets = {}
  await wantHome(); mustReach()
  const {errors} = await lead(kind + "s"), all = await setsOf(kind), tabs = el("nav", {className: "tabs", ariaLabel: "Libraries"}, ...sameName(myLibraries()).map(g => el("a", {href: libraryLink(g[0])}, icon(g[0].kind), g[0].title)))
  setTabs(tabs, kind)
  return () => { show(el("h1", {}, SETS[kind]), el("div", {className: "strips"}, tabs), ...troubles(errors), ...(all.length ? [el("div", {className: "grid"}, ...all.map(s => setCard(kind, s)))] : errors.length ? [] : [el("p", {className: "lead"}, `Your servers have no ${kind}s.`)])); tabs.querySelector("[aria-current]")?.scrollIntoView({block: "nearest", inline: "center"}) }
}
pages.set = async (kind, title, ...of) => {
  const refs = of.flatMap((server, n) => n % 2 ? [] : [{server, id: of[n + 1] ?? ""}])
  const got = await Promise.all(refs.map(r => lead(kind, r).catch((e): Lead => ({items: [], errors: [{server: "", error: reason(e)} as Problem]}))))
  const all = oneEach(got.flatMap(g => g.items).filter(isOn)), films = all.filter(i => i.kind !== "show")
  const go = (order: Card[]) => { queue = order; const first = order.find(i => !i.seen) ?? order[0]; getItem(first.server, first.id).then(i => openPlayer(titleOf(i), {server: i.server, id: i.id, ...usualTracks(i)}, early(i.resume), i)).catch(playerFail) }
  const mixed = () => { const o = films.map(i => ({...i, seen: false})); for (let n = o.length - 1; n > 0; n--) { const k = Math.floor(Math.random() * (n + 1)); [o[n], o[k]] = [o[k], o[n]] } return o }
  const errors = got.flatMap(g => g.errors)
  return () => show(bar(title, "#/sets/" + kind), ...troubles(errors),
    ...(films.length > 1 ? [el("div", {className: "acts"}, el("button", {type: "button", className: "main", onclick: () => go(films)}, icon("play"), "Play all"), el("button", {type: "button", onclick: () => go(mixed())}, "Shuffle"))] : []),
    ...(all.length ? [grid(all)] : errors.length ? [] : [el("p", {className: "lead"}, "There's nothing here that Mizly can play.")]))
}

// ---------- signing in to Jellyfin with a short code
async function quickConnect(address: string) {
  const there = await HOME?.who(address).catch(() => null)
  const {key, code, name} = await api<{key: string, code: string, name: string}>("/api/connect/quick", {address, home: there?.id})
  const says = el("p", {role: "status"}, "Waiting for approval…")
  show(bar(`Connect to ${name}`, "#/connect/jellyfin"), el("div", {className: "lobby typed"}, el("p", {}, "In Jellyfin on a device where you're signed in, tap your profile picture, then Quick Connect, and enter"), el("p", {className: "code"}, code.replace(/^(...)(...)$/, "$1 $2")), ...(OPENS ? [opensAt(`${/^https?:/i.test(address) ? "" : "http://"}${address.trim().replace(/\/+$/, "")}/web/#/quickconnect?code=${code}`, "Open Jellyfin")] : []), says))
  const look = async () => {
    if (!says.isConnected) return
    try { if ((await api<{approved?: boolean}>("/api/connect/quick/" + key)).approved !== false) { forgetHome(); if (says.isConnected) arrive(); return } }
    catch (e) { if (!hiccup(e)) return says.replaceWith(el("p", {className: "bad", role: "alert"}, reason(e)), el("a", {href: "#/connect/jellyfin", className: "main"}, "Start again")) }
    setTimeout(look, 2000)
  }
  setTimeout(look, 2000)
}
