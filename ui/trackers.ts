// Trackers keep what someone has watched. Mizly tells them when a title ends, and passes on stars and the watchlist.
type Tracker = {type: string, code: boolean, id?: string, account?: string}
const TRACKERS: Record<string, {name: string, sub: string, key?: string, keys?: string} | undefined> = {
  metadb: {name: "MetaDB", sub: "Movies, shows and anime", key: "Create one on MetaDB under Settings, Imports and apps", keys: "https://metadb.net"},
  trakt: {name: "Trakt", sub: "Movies and shows. Free accounts can connect one app"},
  simkl: {name: "Simkl", sub: "Movies, shows and anime"},
  mdblist: {name: "MDBList", sub: "Movies and shows", key: "On MDBList under Preferences, API", keys: "https://mdblist.com/preferences/#api"},
  anilist: {name: "AniList", sub: "Anime"},
}
SETTINGS.services = async () => {
  const [all, discord] = await Promise.all([api<Tracker[]>("/api/trackers").catch(async e => {
    if (!(e instanceof Failure) || e.status !== 404) throw e   // an older app only knows the first
    return [{type: "metadb", code: true, ...await api<{id?: string, name?: string}>("/api/metadb").then(m => ({id: m.id, account: m.name}))}]
  }), knowDiscord(), knowSeerr()]), arrs = mayCalendar ? (await api<{from: {name: string}[]}>("/api/calendar").catch(() => ({from: []}))).from : []
  return () => show(bar("Services", "#/settings"), el("h2", {}, "Trackers"), el("p", {className: "lead"}, "Titles are marked as watched once you've seen most of them. Your ratings and watchlist are sent too. Mizly never reads anything from these services."),
    group(...all.map(t => { const about = TRACKERS[t.type]!; return line({lead: pic(t.id ? "check" : "link"), title: about.name, sub: t.id ? t.account || "Connected" : about.sub, trail: t.id ? el("small", {}, "Connected") : undefined, onclick: () => t.id ? leaveTracker(t) : joinTracker(t).catch(fail)}) })),
    ...(all.some(t => t.type === "trakt") ? [el("p", {className: "lead", translate: false}, "Mizly uses Trakt but is not endorsed or certified by Trakt.")] : []),   // Trakt asks for these words
    ...(seerr || mayCalendar ? [el("h2", {}, "Requests and calendar"), group(
      ...(seerr ? [line({lead: pic(seerr.id ? "check" : "plus"), title: "Seerr", sub: seerr.name ?? "Request titles you don't have", href: "#/settings/requests"})] : []),
      ...(mayCalendar ? [line({lead: pic(arrs.length ? "check" : "calendar"), title: "Sonarr and Radarr", sub: arrs.map(f => f.name).join(", ") || "Upcoming releases in the calendar", href: "#/settings/calendar"})] : []))] : []),
    ...(discord ? [el("h2", {}, "On this computer"), group(option("Discord", "Shows your friends what you're watching", el("input", {type: "checkbox", role: "switch", checked: store.get("discord") === "on", onchange: e => { store.set("discord", e.target.checked ? "on" : ""); tellDiscord() }})))] : []))
}
function leaveTracker(t: Tracker) {
  const box = sheet(TRACKERS[t.type]!.name, el("p", {}, "Your history there is kept."), sureButton("Disconnect", "Tap again to disconnect", () => api("/api/connections", {remove: t.id}).then(() => { box.close(); route() })))
}
async function joinTracker(t: Tracker) {
  const {name, key, keys} = TRACKERS[t.type]!, at = t.type === "metadb" ? "/api/metadb" : "/api/trackers", done = () => { toast(name + " is connected"); location.hash === "#/settings/services" ? route() : location.hash = "#/settings/services" }
  const withKey = () => {
    const typed = field("API key", {type: "password", autocomplete: "off"}, key)
    return [form([typed], "Connect", async () => { await api(t.type === "metadb" ? at : at + "/mdblist/key", {key: typed.input.value}); done() }), ...(TV ? [] : [opensAt(keys!, `Open ${name}`)])]
  }
  const top = bar(`Connect to ${name}`, "#/settings/services"), onlyKey = (...why: Kid[]) => show(top, el("div", {className: "meet"}, ...why, ...withKey()))
  if (!t.code) return onlyKey()
  // The site opens at once, with the code in its address. Browsers only allow that right at the click, so the tab comes first. A TV shows a square to scan instead.
  const fills = (to: {url: string, link?: string}) => !!to.link && to.link !== to.url || ["trakt", "simkl"].includes(t.type), tab = !APP && !DESKTOP && fills({url: ""}) ? open("", "_blank") : null
  let got: {key: string, code: string, url: string, link?: string}
  try { got = await api(t.type === "metadb" ? at + "/code" : `${at}/${t.type}/code`, {}) } catch (e) { tab?.close(); if (!key) throw e; return onlyKey(el("p", {className: "bad", role: "alert"}, reason(e))) }
  // Trakt and Simkl fill in a code that's in the address. For the others the button copies it.
  const link = got.link && got.link !== got.url ? got.link : fills(got) ? `${got.url}/${got.code}` : got.url
  const copy = () => { if (link === got.url) navigator.clipboard?.writeText(got.code).then(() => toast("Code copied. Paste it there"), () => {}) }
  const says = el("p", {role: "status", className: "waits"}, "Mizly continues automatically once you approve"), shown = el("p", {className: "code", translate: false, ariaLabel: [...got.code].join(" ")}, got.code)
  if (fills(got) && !TV) { if (tab) { tab.opener = null; tab.location.href = link } else if (OPENS && (APP || DESKTOP)) location.href = link }
  show(top, TV ? el("div", {className: "lobby typed scan"}, qrCode(link), el("div", {}, el("p", {}, "Scan this with your phone, or open the address on any device and enter the code"),
    el("b", {translate: false}, got.url.replace(/^https?:\/\/(www\.)?/, "")), shown, says))
    : el("div", {className: "lobby typed"}, el("p", {}, fills(got) ? "It opens in your browser. Approve Mizly there, then come back." : "The button copies this code. Paste it on the page that opens."), shown, Object.assign(opensAt(link, `Open ${name}`), {onclick: copy}), says),
    ...(key ? [el("details", {className: "other"}, el("summary", {}, "Use a key instead"), ...withKey())] : []))
  for (const until = Date.now() + 14 * 60e3; Date.now() < until;) {
    await new Promise(ok => setTimeout(ok, 5000))
    if (!says.isConnected) return
    try { if ((await api<{approved?: boolean}>(`${at}/code/${got.key}`)).approved !== false) return done() }
    catch (e) { if (!hiccup(e)) { says.className = "bad"; says.textContent = reason(e); return } }
  }
  says.className = "bad"; says.textContent = "That code is too old. Start again"
}
/** Opens in the browser someone uses, not inside the app. */
const opensAt = (href: string, text: string) => el("a", {href, target: "_blank", rel: "noopener", className: "main"}, icon("link"), text)

/** What someone watches, on Discord. Only in the apps for computers, only if they want it, and nothing about where it comes from. */
let discordID: string | undefined
const knowDiscord = async () => OWN?.discord ? discordID ??= await api<{id?: string}>("/api/discord").then(d => d.id ?? "", () => "") : ""
async function tellDiscord() {
  if (!OWN?.discord || store.get("discord") !== "on" && !onDiscord) return
  const id = store.get("discord") === "on" ? await knowDiscord() : "", item = !box.hidden && !me?.kids && watching?.item
  if (!id || !item || video.paused || !video.duration) { if (onDiscord) OWN.discord(null); onDiscord = false; return }
  const start = Date.now() - video.currentTime * 1000 / speed
  onDiscord = true; OWN.discord({id, title: item.title, sub: [item.code, item.sub].filter(Boolean).join("  "), start, end: start + video.duration * 1000 / speed})
}
let onDiscord = false
if (OWN?.discord) for (const e of ["playing", "pause", "seeked", "ended", "emptied"]) video.addEventListener(e, () => void tellDiscord())

/** For the owner: the ids that Mizly has as an app at each of them. */
function serviceKeys(has: Record<string, string>, save: (s: Record<string, {id: string}>) => Promise<unknown>) {
  const WHERE: Record<string, [string, string]> = {trakt: ["https://app.trakt.tv/settings/apps", "Redirect address: https://app.mizly.org/connected"], simkl: ["https://simkl.com/settings/developer/new/", "An app of the new kind (AUTH V2), for TVs and devices"], mdblist: ["https://mdblist.com/developer/", "A Device Code App"], anilist: ["https://anilist.co/settings/developer", "Redirect URL: https://app.mizly.org/connected. Only the ID, not the secret"],
    discord: ["https://discord.com/developers/applications", "What Discord calls the Application ID, for the apps on computers"]}, nameOf = (type: string) => TRACKERS[type]?.name ?? "Discord"
  const rows = Object.entries(WHERE).map(([type, [href, help]]) => ({type, href, id: field(nameOf(type) + " client ID", {value: has[type] ?? "", autocomplete: "off", required: false}, help)}))
  sheet("Trackers", el("p", {}, "Make Mizly known as an app at each of them, and fill in what they give you. The apps for phones, TVs and computers ask this Mizly for them. These IDs aren't secret, and Mizly needs no secrets here."),
    el("p", {}, ...rows.flatMap(r => [el("a", {href: r.href, target: "_blank", rel: "noopener"}, nameOf(r.type)), " "])),
    form(rows.map(r => r.id), "Save", () => save(Object.fromEntries(rows.map(r => [r.type, {id: r.id.input.value.trim()}])))))
}
