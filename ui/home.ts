// Media servers on this network. The apps can look for them by themselves. A website can only try an address it was given, and the browser asks first:
// Chrome and Edge do since version 142, and then let a secure page open an address at home. Where a browser refuses, an app at home does it instead.
type Homeward = Required<Pick<OwnPlayer, "home" | "who" | "carry">>
const HOME: Homeward | null = OWN?.carry ? OWN as Homeward : OWN || location.protocol !== "https:" ? null : (() => {
  const PRIVATE = /^http:\/\/(10|192\.168|172\.(1[6-9]|2\d|3[01]))(\.\d+)+(:\d+)?$/, PLEX = /^https:\/\/(10-\d+|192-168|172-(1[6-9]|2\d|3[01]))-\d+-\d+\.[0-9a-f]+\.plex\.direct(:\d+)?$/, INFO = "/System/Info/Public", MOST = 16 << 20   // Mizly takes no more
  const get = (url: string, wait: number, more: RequestInit = {}) => fetch(url, {cache: "no-store", credentials: "omit", ...more, signal: AbortSignal.timeout(wait)})
  const who = async (address: string, wait = 60000) => {   // long, because the browser's question waits for an answer
    const typed = address.trim().replace(/\/+$/, ""), at = typed.includes("://") ? typed : "http://" + typed
    if (!PRIVATE.test(at)) return null
    const {Id, ServerName} = await get(at + INFO, wait).then(r => r.json()).catch(() => ({}))
    if (typeof Id !== "string" || !Id) return null
    return {id: Id, name: String(ServerName ?? "")}
  }
  const lately = new Map<string, {at: number, found: Promise<string>}>()
  // A Plex server has a certificate for its address at home, which no other server can show. So an answer there is enough, and no page may read more.
  const plexHome = (tried: string[], wait: number) => Promise.any(tried.filter(a => PLEX.test(a)).slice(0, 8).map(a => get(a + "/identity", wait, {mode: "no-cors"}).then(() => a))).catch(() => "")
  const home = ({type, id, tried, here}: Omit<Homely, "type"> & {type?: ServerType}) => {
    const key = [id, ...tried].join(" "), known = lately.get(key)
    if (known && performance.now() - known.at < 60000) return known.found
    const found = type === "plex" ? lookState().then(s => plexHome(tried, here && s !== "granted" ? 60000 : 2000)) : Promise.any(tried.filter(a => PRIVATE.test(a)).slice(0, 8).map(async a => { if ((await who(a, 2000))?.id !== id) throw Error("another server"); return a })).catch(() => "")
    lately.set(key, {at: performance.now(), found})
    return found
  }
  const sizes = new Map<string, Promise<number>>()
  const carry = async ({type, id, tried, method, path, headers, body}: Errand): Promise<Fetched> => {
    const at = type === "plex" ? "" : await home({id, tried})   // a page may not read what Plex says
    if (!at || !path.startsWith("/")) return {status: 0}
    const pass = Object.fromEntries(Object.entries(headers).filter(([k]) => /^(accept|authorization|content-type|range|x-emby-(token|authorization))$/i.test(k)))
    const r = await get(at + path, 18000, {method, headers: pass, body: body || undefined}), h = (name: string) => r.headers.get(name) ?? ""
    if (+h("content-length") > MOST) { r.body?.cancel(); return {status: 413} }
    const data = new Uint8Array(await r.arrayBuffer())
    let range = h("content-range")
    if (r.status === 206 && !range) {   // some servers don't let a page see which part this is, but the size of the whole tells enough
      if (!sizes.has(path)) sizes.set(path, get(at + path, 18000, {headers: Object.fromEntries(Object.entries(pass).filter(([k]) => k !== "Range"))}).then(w => { w.body?.cancel(); return +(w.headers.get("content-length") ?? 0) }))
      const from = +(pass.Range?.match(/\d+/)?.[0] ?? 0), size = await sizes.get(path)!.catch(() => 0)
      if (!size) { sizes.delete(path); return {status: 0} }
      range = `bytes ${from}-${from + data.length - 1}/${size}`
    }
    return {status: r.status, type: h("content-type"), range, data}
  }
  return {who, home, carry}
})()
/** What the browser says about looking on this network, or "" if it doesn't say. */
async function lookState() {
  for (const name of ["local-network", "local-network-access"]) try { return (await navigator.permissions.query({name: name as PermissionName})).state } catch {}   // each browser knows one name or none
  return ""
}
/** Whether this page may look on this network. A browser would put a question on the screen, so it's only done after someone turned it on, or allowed it before. */
async function mayLook() {
  if (!HOME || OWN) return !!HOME
  const state = await lookState()
  return state ? state === "granted" : !!store.get("home-ok")   // a browser that says nothing may ask again on every visit
}

/** Someone wants this browser to use their home network. Only now may it ask them. Gives whether a server answered. */
async function useHome() {
  store.set("home-ok", "1")
  const all = Object.values(homes), found = await Promise.all(all.map(h => HOME!.home({...h, here: true}).catch(() => "")))
  return found.some(at => at)
}
/** The switch for that, in browsers that can do it. The apps never have to ask. */
async function homeOption() {
  if (!HOME || OWN) return []
  const state = await lookState(), on = await mayLook(), sub = el("small", {}), box = el("input", {type: "checkbox", role: "switch", checked: on, disabled: state === "denied" || state === "granted"})
  sub.textContent = state === "denied" ? "This browser blocks it. Click the icon left of the address to allow it"
    : state === "granted" ? "Films come straight from servers in the same home. To turn it off, click the icon left of the address" : "Films start faster from servers in the same home. Your browser asks for permission once, so choose Allow and let it remember"
  box.onchange = async () => {
    if (!box.checked) return store.set("home-ok", "")
    sub.textContent = "Looking. If your browser asks, choose Allow"
    const found = await useHome()
    sub.textContent = found ? "It works. Films from that server now come over your home network" : "No server at home answered. This works for Plex when you're in the same home, and for others you added with their home address"
  }
  return [el("label", {}, el("span", {}, el("b", {}, "Use my home network"), sub), box)]
}

// ---------- servers that only answer in this home
// Mizly may run somewhere else. It then sends what it wants to ask such a server here, this app or page asks it, and the answer goes back.
// shortcut: only over https. Plain http allows 6 connections at once, and waiting pictures would take them all. Such a Mizly usually runs at home anyway.
if (HOME && location.protocol === "https:") {
  let line: Promise<void> | null = null, hurry = () => {}
  const run = async (a: Errand) => {
    const got = await HOME.carry(a).catch((): Fetched => ({status: 0})), {data} = got
    const sent = await fetch("/api/relay/" + a.key, {method: "POST", body: typeof data === "string" ? Uint8Array.from(atob(data), c => c.charCodeAt(0)) : data ?? null,
      headers: {"X-Status": String(got.status), ...(got.type && {"X-Type": got.type}), ...(got.location && {"X-Location": got.location}), ...(got.range && {"X-Range": got.range})}})
    if (sent.status === 413) await fetch("/api/relay/" + a.key, {method: "POST", headers: {"X-Status": "413"}})   // too big for the nginx in front
  }
  const listen = async (ready: () => void) => {
    for (let wait = 1000; ; wait = Math.min(wait * 2, 30000)) {
      const quiet = new AbortController()
      let timer: number | undefined
      const awake = () => { clearTimeout(timer); timer = setTimeout(() => quiet.abort(), 50000) }   // Mizly says something every 20 seconds
      try {
        awake()
        const answer = await fetch("/api/relay", {method: "POST", signal: quiet.signal, headers: {"Content-Type": "application/json"}, body: "{}"})
        if (answer.status === 401 || answer.status === 404) { line = null; ready(); if (answer.status === 404) helpHome = () => Promise.resolve(); return }   // signed out, or an older Mizly
        if (!answer.ok) throw Error("HTTP " + answer.status)
        const lines = answer.body!.pipeThrough(new TextDecoderStream()).getReader()
        for (let text = ""; ;) {
          const {done, value} = await lines.read()
          if (done) break
          text += value; wait = 1000; awake()
          const whole = text.split("\n"); text = whole.pop()!
          for (const one of whole) if (one) { ready(); const a = JSON.parse(one) as Partial<Errand>; if (a.key) run(a as Errand).catch(() => {}) }
        }
      } catch {}
      clearTimeout(timer)
      line = new Promise(ok => { ready = ok; setTimeout(ok, 2000) })   // so what the page asks meanwhile waits for the connection
      await new Promise<void>(ok => { hurry = ok; setTimeout(ok, wait) })
    }
  }
  helpHome = async () => { if (line || await mayLook()) { hurry(); await (line ??= new Promise<void>(ready => { setTimeout(ready, 2000); void listen(ready) })) } }
  document.addEventListener("visibilitychange", () => { if (!document.hidden) hurry() })
}
