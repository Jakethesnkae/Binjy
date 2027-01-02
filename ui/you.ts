// The top of the front page on a phone: Mizly's name, and a round button for everything that isn't a tab. On anything wider the rail has all of it.
$("you").onclick = () => {
  const {name} = me!, to = (lead: Icon, title: string, href: string) => line({lead: pic(lead), title, href})
  const box: HTMLDialogElement = el("dialog", {className: "yours-menu", ariaLabel: "Your menu", onclick: e => { if (e.target === box) box.close() }, onclose: () => box.remove()},
    el("a", {className: "me-line", href: alone() ? "#/settings/profiles" : "#/settings"}, avatar(name), el("span", {}, el("b", {translate: false}, name), el("small", {}, alone() ? "Switch profile" : me!.email)), icon("next")),
    el("nav", {}, ...(seerr?.id ? [to("plus", "Requests", "#/requests")] : []), to("people", "Watch together", "#/party"), ...(mayKeep && !TV ? [Object.assign(to("download", "Downloads", "#/settings/downloads"), {className: "on-top"})] : []), ...(isAdmin() ? [to("gauge", "Admin", "#/admin")] : [])),
    el("nav", {}, to("settings", "Settings", "#/settings")))
  document.body.append(box); box.showModal()
}
$("far").append(icon("remote"))
$("far").onclick = () => elsewhere().length ? openRemote() : toast("Nothing is playing on your other devices")

/** What to watch next: like what they're in the middle of, the best they haven't seen, and a genre that luck picks. */
pages.foryou = async () => {
  await wantHome(); mustReach()
  let wrong: unknown
  const sets = sameName(myLibraries()), begun = [...new Map((home!.rows.find(r => r.title === "Continue Watching")?.items ?? []).map(i => [i.poster, i])).values()].slice(0, 3)
  const best = async (title: string, libraries: Library[], genre = "") => { const b = readLibraries(libraries, {sort: "rating", genre, unseen: true}); await b.read(); return {title, serverName: "", items: b.out.filter(i => !i.seen).slice(0, 24)} }
  const some = sets[Math.floor(Math.random() * sets.length)], byLuck = async () => {   // a row of a genre, which has to be known first
    const genres = some ? await genresOf(some).catch(() => null) ?? [] : [], genre = genres[Math.floor(Math.random() * genres.length)]
    return genre ? best(genre, some, genre) : null
  }
  const rows = await Promise.all([
    ...sets.slice(0, 3).map(s => best(`Top rated in ${s[0].title}`, s)),
    ...begun.map(i => lead("like", {server: i.server, id: i.kind === "episode" ? i.poster : i.id}).then(({items}) => ({title: `Because you're watching ${i.title}`, serverName: "", items: oneEach(items.filter(isOn))}))),
    byLuck()].map(p => p.catch(e => { wrong = e; return null })))
  const full = rows.filter((r): r is Shelf => !!r?.items.length)
  if (!full.length && wrong) throw wrong
  return () => show(TV && prefs.hero !== false && full.length ? front : el("div", {className: "head"}, el("h1", {}, "For You")), ...(full.length ? full.map(r => shelf(r, false)) : [el("p", {className: "lead"}, "Nothing to suggest yet.")]))
}
// These pages leave room for the phone's clock and buttons themselves, so the app may put pictures behind those. It answers with --high and --low.
if (APP && !TV) (window as unknown as {ReactNativeWebView?: {postMessage(what: string): void}}).ReactNativeWebView?.postMessage("edge")
