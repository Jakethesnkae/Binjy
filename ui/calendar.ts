// What's coming, from someone's own Sonarr and Radarr.
type Coming = {kind: "episode" | "movie", title: string, sub: string, code: string, on: string, how?: string, here: boolean, poster: string, ids?: string[]}
type Calendar = {items: Coming[], from: {id: string, type: string, name: string}[], errors: Problem[]}
const OUT: Record<string, string> = {cinema: "In cinemas", digital: "Digital release", disc: "On disc"}

const dayName = (day: Date) => {
  const now = new Date(), n = Math.round((+new Date(day.getFullYear(), day.getMonth(), day.getDate()) - +new Date(now.getFullYear(), now.getMonth(), now.getDate())) / 864e5)   // rounded, for the days when the clocks change
  return n === -1 ? "Yesterday" : n === 0 ? "Today" : n === 1 ? "Tomorrow" : day.toLocaleDateString([], {weekday: "long", day: "numeric", month: "long"})
}
/** A movie only has a day, which is that day everywhere. An episode has a time. */
const whenOf = ({on}: Coming) => new Date(on.includes("T") ? on : on + "T00:00:00")

/** Goes to the title's own page if a server has it. Otherwise the link leads to a search, where it can be requested. */
function straight(c: Coming, a: HTMLElement) {
  a.addEventListener("click", async e => {
    if (e.ctrlKey || e.metaKey || e.button) return
    e.preventDefault()
    const mine = visit, kind = c.kind === "movie" ? "movie" : "show"
    const same = (i: Card) => i.kind === kind && (agree(i.ids, c.ids) ?? (i.title.toLowerCase() === c.title.toLowerCase() && (kind === "show" || i.sub === c.sub)))
    let found: Card | undefined
    a.setAttribute("aria-busy", "true")
    const stop = new AbortController(), look = (items: Card[]) => { found ??= items.find(same); if (found) stop.abort() }
    await Promise.race([searchAll(c.title, stop.signal, look).catch(() => {}), new Promise(ok => setTimeout(ok, 6000))])
    a.removeAttribute("aria-busy")
    if (mine === visit) location.hash = found ? itemLink(found) : (a as HTMLAnchorElement).hash
  })
  return a
}
pages.calendar = async () => {
  const d = await api<Calendar>("/api/calendar"), days = new Map<string, Coming[]>()
  for (const c of [...d.items].sort((a, b) => +whenOf(a) - +whenOf(b))) { const day = dayName(whenOf(c)); days.set(day, [...days.get(day) ?? [], c]) }
  const row = (c: Coming) => straight(c, line({lead: el("div", {className: "tiny"}, wishPicture(c)), title: c.title,
    sub: [c.code, c.sub, c.on.includes("T") ? whenOf(c).toLocaleTimeString([], {hour: "numeric", minute: "2-digit"}) : OUT[c.how ?? ""], c.here && "Ready to watch"].filter(Boolean).join(", "), href: "#/search/" + encodeURIComponent(c.title)}))
  return () => show(el("h1", {}, "Calendar"), ...problems(d.errors), ...[...days].flatMap(([day, all]) => [el("h2", {}, day), group(...all.map(row))]),
    ...(d.from.length ? d.items.length || d.errors.length ? [] : [el("p", {className: "lead"}, "Nothing in the next four weeks.")] : [el("p", {className: "lead"}, "Connect Sonarr or Radarr to see what's coming."), el("a", {href: "#/settings/calendar", className: "main"}, "Connect")]))
}
SETTINGS.calendar = async () => {
  const {from} = await api<Calendar>("/api/calendar")
  const address = field("Address", {placeholder: "192.168.1.20:8989", autocapitalize: "none", inputMode: "url"}, "The address you use for Sonarr or Radarr in a browser.")
  const key = field("API key", {type: "password", autocomplete: "off"}, "In Sonarr or Radarr under Settings, General")
  return () => show(bar("Calendar", "#/settings/services"), el("p", {className: "lead"}, "Shows upcoming episodes and movies. Mizly only reads the calendar."),
    ...(from.length ? [group(...from.map(f => line({lead: pic("calendar"), title: f.name, sub: "Connected", onclick: () => { const box = sheet(f.name, sureButton("Disconnect", "Tap again to disconnect", () => api("/api/connections", {remove: f.id}).then(() => refresh(box)))) }}))), el("h2", {}, "Add another")] : []),
    form([address, key], "Connect", async () => { const {name} = await api<{name: string}>("/api/calendar", {address: address.input.value, key: key.input.value}); toast(name + " is connected"); await loadMe(); route() }))
}
