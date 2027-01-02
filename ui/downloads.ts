// Titles kept on this device, inside the apps for phones and computers. Mizly itself gets them, one after the other.
type Kept_ = {key: string, item: Card, length: number, state: "waiting" | "loading" | "done" | "failed", why: string, have: number, size: number, kbps: number, audio: string, sub: string}
type Keeping = {items: Kept_[], free?: number, follows?: {server: string, id: string, title: string}[]}
let mayKeep = !!store.get("keeps")   // whether this Mizly can, as it said last time
const IOS = / iOS$/.test(navigator.userAgent)
const allKept = async (): Promise<Keeping> => mayKeep && !TV ? api<Keeping>("/api/downloads").catch(() => ({items: []})) : {items: []}
const gigabytes = (n: number) => n >= 1e9 ? (n / 1e9).toFixed(1) + " GB" : Math.max(1, Math.round(n / 1e6)) + " MB"
const share_ = (d: Kept_) => d.size ? Math.min(99, Math.floor(d.have / d.size * 100)) : 0
const howFar = (d: Kept_) => d.state === "done" ? gigabytes(d.have) : d.state === "failed" ? d.why : d.state === "loading" ? `${share_(d)}% of ${gigabytes(d.size)}` : holds() ? "Waiting for Wi-Fi" : d.why ? `Waiting: ${d.why}` : "Waiting"
const keptPicture = (d: Kept_) => el("div", {className: "tiny"}, el("div", {className: "art"}, el("img", {alt: "", src: `/api/downloads/${d.key}/picture`, onerror: e => (e.target as Element).replaceWith(el("span", {}, d.item.title))})))

// Only some can tell mobile data from Wi-Fi: an Android phone does, an iPhone and a computer don't.
const net = (navigator as {connection?: EventTarget & {type?: string}}).connection
/** Whether downloads wait, because this is mobile data. */
const holds = () => net?.type === "cellular" && !store.get("anyNet")
const sayNet = () => { if (mayKeep && !TV && me && !me.kids && net?.type) api("/api/downloads/hold", {hold: holds()}).catch(() => {}) }
net?.addEventListener("change", sayNet)

/** Asks how good it should be, and starts. */
async function chooseDownload(items: Item[], title: string, done: () => unknown) {
  const [i] = items, [{connections}, {refused}] = await Promise.all([api<{connections: Server[]}>("/api/connections"), api<{refused?: string}>("/api/downloads/may?server=" + encodeURIComponent(i.server)).catch(() => ({refused: ""}))])   // if it can't say, trying tells
  if (refused) return void toast(refused)
  const plex = connections.find(c => c.id === i.server)?.type === "plex"   // smaller ones are a paid feature of Plex's own
  const about = (kbps: number) => { const n = items.reduce((n, i) => n + (kbps ? i.length * kbps * 125 : i.file?.size ?? 0), 0); return n ? "About " + gigabytes(n) : "" }
  const {free} = await allKept(), says = el("p", {role: "status"})
  const start = async (kbps: number) => {
    says.className = ""; says.textContent = "Adding…"
    try { for (const i of items) { const {audio, sub} = usualTracks(i); await api("/api/downloads", {server: i.server, id: i.id, file: i.version, kbps, audio: kbps ? audio ?? "" : "", sub: kbps ? sub ?? "" : ""}) }; box.close(); toast(holds() ? "It downloads once you're on Wi-Fi" : "Downloading. Find it under Settings, Downloads"); done() }
    catch (e) { says.className = "bad"; says.textContent = reason(e); done() }
  }
  const smaller = ([[8000, "1080p"], [4000, "720p"], [1500, "480p"]] as const).filter(([kbps]) => !plex && items.some(i => (i.file?.kbps ?? 0) > kbps * 1.2))
  const box: HTMLDialogElement = sheet("Download " + title, ...(net?.type === "cellular" && !holds() ? [el("p", {className: "bad"}, "You're on mobile data, and this can use a lot of it.")] : []),
    group(line({title: "Original", sub: [about(0), "with every language and subtitle"].filter(Boolean).join(", "), onclick: () => start(0)}), ...smaller.map(([kbps, name]) => line({title: name, sub: about(kbps) + ", with your usual language", onclick: () => start(kbps)}))),
    el("p", {}, [free !== undefined && `${gigabytes(free)} free on this device.`, IOS && "Keep Mizly open until it's done: an iPhone stops it in the background."].filter(Boolean).join(" ")), says)
}
/** What can be done with one that's here, or on its way. */
function keptMenu(d: Kept_, done: () => unknown, whole?: boolean) {
  const act = (path: string) => () => api("/api/downloads/" + path, {key: d.key}).then(() => { box.close(); done() }, e => toast(reason(e)))
  const box: HTMLDialogElement = sheet(d.item.title, facts(d.item.code, d.item.sub, howFar(d)), group(
    ...(d.state === "done" && whole ? [line({lead: pic("play"), title: d.item.percent ? "Resume" : "Play", onclick: () => { box.close(); getItem(d.item.server, d.item.id).then(i => openPlayer(titleOf(i), {server: i.server, id: i.id, ...usualTracks(i)}, early(i.resume), i)).catch(playerFail) }}), line({lead: pic("about"), title: "View details", href: itemLink(d.item)})] : []),
    ...(d.state === "failed" ? [line({lead: pic("again"), title: "Try again", onclick: act("retry")})] : [])),
    sureButton(d.state === "done" ? "Remove from this device" : "Cancel", d.state === "done" ? "Tap again to remove it" : "Tap again to cancel", act("drop")))
}
/** The button on a title's page. It shows how far a download is. */
function keepTool(i: Item) {
  if (!mayKeep || TV || me?.kids || i.kind === "show") return []
  let now: Kept_ | undefined
  const b: HTMLButtonElement = labelled("download", "Download", () => now ? keptMenu(now, look) : chooseDownload([i], i.title, look).catch(e => toast(reason(e))))
  let timer: number | undefined
  const look = async () => {
    clearTimeout(timer)
    now = (await allKept()).items.find(d => d.item.server === i.server && d.item.id === i.id)
    relabel(b, now?.state === "done", !now ? "Download" : now.state === "done" ? "Downloaded" : now.state === "failed" ? "Failed" : now.state === "loading" ? share_(now) + "%" : "Waiting")
    if (now && now.state !== "done" && now.state !== "failed") { clearTimeout(timer); timer = setTimeout(() => { if (b.isConnected) look() }, 1500) }
  }
  look()
  return [b]
}
/** The same for a season. `episodes` gives the ones that are open now. */
function keepSeason(title: string, episodes: () => {server: string, id: string}[]) {
  if (!mayKeep || TV || me?.kids) return []
  const b: HTMLButtonElement = el("button", {type: "button", onclick: async () => {
    b.disabled = true
    try {
      const have = new Set((await allKept()).items.map(d => keyOf(d.item))), all = await Promise.all(episodes().filter(e => !have.has(keyOf(e))).map(e => getItem(e.server, e.id)))
      all.length ? await chooseDownload(all, plural(all.length, "episode", "episodes") + " of " + title, () => {}) : toast("These are already downloaded")
    } catch (e) { toast(reason(e)) }
    b.disabled = false
  }}, icon("download"), "Download season")
  return [b]
}
/** New episodes of a show come by themselves from now on. */
function followTool(i: Item) {
  if (!mayKeep || TV || me?.kids) return []
  let on = false
  const b: HTMLButtonElement = labelled("load", "Auto-download", async () => {
    if (on) return void await set({on: false})
    const {connections} = await api<{connections: Server[]}>("/api/connections").catch(e => { toast(reason(e)); return {connections: null} })
    if (!connections) return
    const plex = connections.find(c => c.id === i.server)?.type === "plex"
    const go = (kbps: number) => { box.close(); void set({on: true, kbps}) }
    const box: HTMLDialogElement = sheet("New episodes", el("p", {}, `New episodes of ${i.title} download to this device while Mizly is open, and are removed a day after you watch them. Mobile data isn't used when Mizly can detect it.`),
      group(line({title: "In original quality", onclick: () => go(0)}), ...(plex ? [] : [line({title: "In 1080p", onclick: () => go(8000)}), line({title: "In 720p", onclick: () => go(4000)})])))
  })
  const set = async (what: {on: boolean, kbps?: number}) => { try { await api("/api/downloads/follow", {server: i.server, id: i.id, ...what}); on = what.on; dress(); toast(on ? "New episodes download automatically" : "Auto-download is off") } catch (e) { toast(reason(e)) } }
  const dress = () => relabel(b, on, on ? "Auto-downloading" : "Auto-download")
  void allKept().then(d => { on = !!d.follows?.some(f => f.server === i.server && f.id === i.id); dress() })
  return [b]
}
/** Looks for them now and then, for as long as Mizly is open. */
const lookForEpisodes = () => { if (mayKeep && !TV && me && !me.kids && net?.type !== "cellular") api("/api/downloads/check", {watched: !!store.get("dropWatched")}).catch(() => {}) }
setTimeout(sayNet, 1500); setTimeout(lookForEpisodes, 20000); setInterval(lookForEpisodes, 30 * 6e4)

/** On Home: what's here, also when no server can be reached. */
const keptShelf = async () => { const items = (await allKept()).items.filter(d => d.state === "done").map(d => d.item).reverse(); return items.length ? [{title: "On this device", serverName: "", items}] : [] }

SETTINGS.downloads = async () => {
  const list = el("div"), free = el("p", {className: "lead"}), page = visit
  let timer: number | undefined, drawn = ""
  const draw = async () => {
    const d = await allKept(), used = d.items.reduce((n, i) => n + i.have, 0)
    if (page !== visit) return
    free.textContent = d.items.length ? `${gigabytes(used)} used${d.free === undefined ? "" : `, ${gigabytes(d.free)} free`}.` : "No downloads yet. Open a title and press Download to watch it offline."
    const same = d.items.map(k => k.key + k.state).join(), rows = [...list.querySelectorAll<HTMLElement>("[data-key]")]
    if (d.items.length && same === drawn) {   // the pictures stay as they are
      d.items.forEach((k, n) => { rows[n].querySelector("small")!.textContent = howFar(k); rows[n].onclick = () => keptMenu(k, draw, true) })
      clearTimeout(timer); timer = setTimeout(draw, d.items.some(k => k.state === "loading" || k.state === "waiting") ? 1500 : 5000)
      return
    }
    drawn = same
    const at = (document.activeElement as HTMLElement | null)?.dataset.key
    list.replaceChildren(...(d.items.length ? [group(...d.items.map(k => { const row = line({lead: keptPicture(k), title: [k.item.title, k.item.code].filter(Boolean).join("  "), sub: howFar(k), onclick: () => keptMenu(k, draw, true)}); row.dataset.key = k.key; return row }))] : []))
    if (at) list.querySelector<HTMLElement>(`[data-key="${at}"]`)?.focus()
    clearTimeout(timer); timer = setTimeout(draw, d.items.some(k => k.state === "loading" || k.state === "waiting") ? 1500 : 5000)
  }
  await draw()
  const {follows = []} = await allKept(), by = el("div", {}, el("h2", {}, "New episodes download automatically"), group(...follows.map(f => line({lead: pic("load"), title: f.title, href: itemLink(f)}))))
  const set = (on: boolean, change: (on: boolean) => unknown) => el("input", {type: "checkbox", role: "switch", checked: on, onchange: e => { change(e.target.checked); void draw() }})
  const choices = group(...(net?.type ? [option("Download only on Wi-Fi", "Downloads wait while you're on mobile data", set(!store.get("anyNet"), on => { store.set("anyNet", on ? "" : "1"); sayNet() }))] : []),
    option("Remove watched downloads", "A day after you've watched them on this device", set(!!store.get("dropWatched"), on => store.set("dropWatched", on ? "1" : ""))))
  return () => show(bar("Downloads", "#/settings"), free, list, ...(follows.length ? [by] : []), choices)
}
