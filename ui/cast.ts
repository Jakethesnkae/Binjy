// Playing on a TV that isn't running Mizly, inside the apps: Chromecasts, TVs that take films over DLNA, and on an iPhone whatever AirPlay finds.
// In here such a TV is one more device, so Mizly Control steers it like the others.
type Cast = {id: string, name: string, how: "chromecast" | "dlna", taken: boolean, state?: Playing & {loading?: boolean}}
let mayCast = false, casts: Cast[] = [], casting = false, heeding = false, askedCasts = 0, redrawCasts: (() => void) | null = null   // casting: whether something played on a TV when last asked
/** What an iPhone's app does by itself, because Apple lets no page or server look around: it finds Chromecasts and opens the AirPlay list. */
const native = () => (window as {mizlyCast?: {look(): void, airplay?(): void}}).mizlyCast
Object.assign(window, {mizlyCasts: (found: {id: string, name: string, model: string, address: string}[]) => mayCast && api("/api/cast/found", {found}).then(() => heedCasts(), () => {})})

async function heedCasts(look = false) {
  if (!mayCast || TV || heeding && !look) return   // a slow answer isn't asked for twice
  askedCasts = performance.now()
  if (look) native()?.look()
  heeding = true
  const got = await api<{tvs: Cast[], looking: boolean}>("/api/cast" + (look && !native() ? "?look" : "")).catch(() => null)
  heeding = false
  if (!got) return
  casts = got.tvs; casting = casts.some(c => c.state)
  devices = casts.filter(c => !c.taken).map(c => ({id: c.id, name: c.name, kind: "tv" as const, age: 0, heard: performance.now(), ...(c.state && {state: c.state})}))
  redrawCasts?.(); drawDevices()
}
setInterval(() => {
  if (!mayCast || document.hidden) return
  if (performance.now() - askedCasts > (casting || redrawCasts ? 950 : 30000)) void heedCasts()
}, 1000)
document.addEventListener("visibilitychange", () => { if (!document.hidden) void heedCasts() })

/** Plays there what plays here, from the same place. */
async function castTo(tv: Cast) {
  const now = playingNow()
  if (!now) return
  await api("/api/cast/play", {tv: tv.id, server: now.server, id: now.id, file: watching?.source.file, at: now.at, audio: now.audio ?? "", sub: now.sub ?? "", quality: now.quality})
  closePlayer(); await heedCasts(); openRemote(tv.id)
}
function castMenu() {
  const list = el("div", {className: "group"}), note = el("p", {className: "note", role: "status"}), menu = paper("Play on a TV", list, note), began = performance.now()
  let starting = "", drawn = ""
  redrawCasts = () => {
    const key = JSON.stringify([casts.map(c => [c.id, c.name, c.state?.title, c.taken]), starting, performance.now() - began > 5000])
    if (key === drawn) return
    drawn = key
    list.replaceChildren(...(native()?.airplay ? [line({lead: pic("cast"), title: "AirPlay", sub: "Apple TV and AirPlay TVs", onclick: () => { menu.close(); native()!.airplay!() }})] : []),
      ...casts.map(c => line({lead: pic("cast"), title: c.name, sub: c.id === starting ? "Starting…" : c.state ? `Playing ${c.state.title}` : c.taken ? "In use by someone else" : c.how === "chromecast" ? "Chromecast" : "TV on your network", onclick: () => {
        if (starting) return
        starting = c.id; redrawCasts?.()
        castTo(c).then(() => menu.close(), e => { starting = ""; redrawCasts?.(); note.textContent = reason(e) })
      }})))
    list.hidden = !list.children.length
    note.textContent = performance.now() - began < 5000 ? "Looking for TVs…" : casts.length ? "" : "No TV found. It has to be on, and on the same network as this device."
  }
  menu.classList.add("pop"); box.append(menu); menu.show(); menu.addEventListener("close", () => { redrawCasts = null; wake() }); wake()
  redrawCasts(); void heedCasts(true)
}
drawDevices()
