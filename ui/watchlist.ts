// Titles kept for later: the favorites on Jellyfin, Emby and Silo, and the watchlist of a Plex account.
type Later = {id: string, kind: "movie" | "show", title: string, year: string, poster: string}

/** Whether any copy of it is on the watchlist. */
const isSaved = async (i: Item) => (await Promise.all([i, ...await copiesOf(i)].map(({server, id}) => api<{saved: boolean}>("/api/saved?" + new URLSearchParams({server, id})).then(d => d.saved, () => false)))).includes(true)
/** Shows on a button, or in a menu, whether it's saved, and changes that. Older apps and episodes have none. */
function saveTool(i: Item) {
  if (!store.get("watchlist") || i.kind === "episode") return []
  let on = false
  const b: HTMLButtonElement = labelled("bookmark", "Watchlist", async () => { b.disabled = true; if (await marked(i, on ? "unsave" : "save")) { on = !on; dress() } b.disabled = false }), dress = () => relabel(b, on, on ? "On your watchlist" : "Watchlist")
  isSaved(i).then(is => { on = is; dress() })
  return [b]
}

pages.watchlist = async () => {
  const back = backFromPlex("watchlist")
  if (back?.key) await api("/api/watchlist/plex", {key: back.key}).then(() => toast("Your Plex watchlist is connected"), e => toast(reason(e)))
  const [got] = await Promise.all([soon<{items: Card[], missing: Later[], errors: Problem[], plex: boolean, account: string, favorites: boolean}>("/api/watchlist"), wantHome().catch(() => {})])   // Home knows which server goes first
  const d = {...got, items: got.items.filter(isOn)}
  const missing = (l: Later) => el("a", {className: "card", href: "#/watchlist", onclick: e => {
    e.preventDefault()
    const box = sheet(l.title, facts(KIND[l.kind], l.year), group(line({lead: pic("search"), title: "Search for it", sub: seerr?.id ? "Or request it" : "", href: "#/search/" + encodeURIComponent(l.title)})),
      sureButton("Remove from watchlist", "Tap again to remove it", () => api("/api/watchlist/drop", {id: l.id}).then(() => refresh(box), e => toast(reason(e)))))
  }}, wishPicture(l), el("b", {}, l.title), facts(KIND[l.kind], l.year))
  const plex = d.account ? line({lead: badge("plex"), title: "Your Plex watchlist", sub: "Connected", onclick: () => {
    const box = sheet("Your Plex watchlist", el("p", {}, "It stays on Plex. Mizly stops showing it and forgets this sign-in."), sureButton("Disconnect", "Tap again to disconnect", () => api("/api/connections", {remove: d.account}).then(() => refresh(box))))
  }}) : line({lead: badge("plex"), title: "Use your Plex watchlist", sub: "Approve Mizly on Plex's site once more, this time for your account", onclick: () => startPlex({page: "watchlist"}).catch(e => toast(reason(e)))})
  return () => show(el("h1", {}, "Watchlist"), ...troubles(d.errors), ...(d.items.length ? [grid(oneEach(d.items))] : d.missing.length || d.errors.length ? [] : [el("p", {className: "lead"}, "Your watchlist is empty. Open a title and press Watchlist to save it for later.")]),
    ...(d.missing.length ? [el("h2", {}, "Not on your servers"), el("div", {className: "grid"}, ...d.missing.map(missing))] : []),
    ...(d.plex || d.account ? [el("h2", {}, "Plex"), group(plex)] : []), ...(d.favorites ? [el("p", {className: "dim"}, "On Jellyfin, Emby and Silo these are your favorites, so you see them in their own apps too.")] : []))
}
