const $ = (id: string) => document.getElementById(id)!
const main = $("main")
// Titles and errors come from remote servers, so everything goes in as text, never as HTML.
type Kid = Node | string
type Props<T> = {[P in keyof T]?: P extends "style" | "autocomplete" ? string : NonNullable<T[P]> extends (this: any, e: infer E extends Event) => any ? ((e: E & {target: T}) => unknown) | null
  : T[P] extends string ? T[P] | number : T[P]}
const el = <K extends keyof HTMLElementTagNameMap>(tag: K, props: Props<HTMLElementTagNameMap[K]> = {}, ...kids: Kid[]) => { const n = Object.assign(document.createElement(tag), props); n.append(...kids); return n }
const show = (...kids: Kid[]) => {
  // As classes, because a rule with :has() about the whole page is worked out again with every press of a remote.
  const told = kids.some(k => k instanceof Element && k.className === "front")
  main.classList.toggle("told", told); document.documentElement.toggleAttribute("data-telling", told); main.classList.remove("sided")
  main.replaceChildren(...kids)
}
const store = {get(k: string) { try { return localStorage.getItem(k) } catch { return null } }, set(k: string, v: string) { try { localStorage.setItem(k, v) } catch {} }}

// The Android app adds its name to the browser's, and on a TV also that. It handles mizly: links itself.
const APP = / MizlyApp\//.test(navigator.userAgent), TV = / MizlyApp\/\S+ TV/.test(navigator.userAgent), DESKTOP = / MizlyDesktop\//.test(navigator.userAgent)
if (APP && !TV) navigator.share = async ({url} = {}) => { location.href = "mizly:share?" + encodeURIComponent(url ?? "") }
if (APP) document.documentElement.dataset.app = ""
if (TV) document.documentElement.dataset.tv = ""

// What went wrong lately, for View logs. Kept in this tab only, and without anyone's sign-in keys.
const logs: string[] = []
function note(kind: string, ...what: unknown[]) {
  const text = what.map(w => w instanceof Error ? w.message : typeof w === "object" ? JSON.stringify(w) : String(w)).join(" ").replace(/((?:token|key|code|secret)=)[^&\s"]+/gi, "$1…").replace(/(\/(?:play|ping|stop|room|plex)\/)[\w-]{12,}/g, "$1…")
  logs.push(`${new Date().toLocaleTimeString()} ${kind}: ${text}`.slice(0, 600)); if (logs.length > 300) logs.shift()
}
for (const kind of ["warn", "error"] as const) { const say = console[kind]; console[kind] = (...a: unknown[]) => { note(kind, ...a); say(...a) } }
addEventListener("error", e => { if (e.message) note("error", e.message) })
addEventListener("unhandledrejection", e => note("error", e.reason))

class Failure extends Error { status?: number }
const failure = (text: string, status: number) => Object.assign(new Failure(text), {status})
/** Whether something is only gone for now: the internet, Mizly or the media server. Goes by the words too, because apps get new pages before a new program. */
const away = (e: unknown) => e instanceof Failure ? e.status! > 501 && /^(Couldn't reach|It took too long|The server answered HTTP 5|Something went wrong)/.test(e.message) : e instanceof TypeError && /fetch|network|load failed/i.test(e.message)
/** What went wrong, in words for people. A browser only says something like "Failed to fetch" when the connection is gone. */
/** Whether asking once more may well work: a lost connection, or a server that's busy. */
const hiccup = (e: unknown) => !(e instanceof Failure) || e.status! >= 500
const reason = (e: unknown) => e instanceof TypeError && away(e) ? "Can't reach Mizly. Check your connection and try again" : e instanceof Error ? e.message : String(e)
let helpHome = () => Promise.resolve()   // set by mpv.ts
const STALE = 6e5, PATIENCE = 75e3
/** A question without an answer fails at some point, so the page can say so and ask again. What someone asked to be done may take long. */
function inTime(question: boolean, answer: Promise<Response>) {
  if (!question) return answer
  let wait: number | undefined
  return Promise.race([answer, new Promise<never>((_, no) => { wait = setTimeout(() => no(failure("Mizly takes too long to answer. Try again", 504)), PATIENCE) })]).finally(() => clearTimeout(wait))
}
async function api<T = unknown>(path: string, body?: object, signal?: AbortSignal): Promise<T> {
  if (!/^\/api\/(auth|prefs|devices)/.test(path)) await helpHome()
  const asked = performance.now(), r = await inTime(!body, fetch(path, {cache: "no-store", signal, ...(body && {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body)})}))   // with a cache, browsers make a second request for the same thing wait for the first
  if (prefs.debug) note("debug", `${path} ${r.status}, ${Math.round(performance.now() - asked)} ms`)
  const said = await r.text().catch(e => { throw signal?.aborted ? e : new TypeError("network") }); let d: any = null   // half an answer is none
  try { d = JSON.parse(said) } catch { if (r.ok && said) throw failure("Something went wrong", 502) }   // not from Mizly, but from what stands in between
  if (!r.ok) throw failure(d?.error || d?.message || "Something went wrong", r.status)
  notOurs(d)
  if (body && !/^\/api\/(prefs|play|opened|renew|devices|cast|room|downloads|signing)\b/.test(path)) outOfDate()
  return d
}
/** What the servers said a moment ago, so a page they come back to is there at once. All of it goes as soon as somebody watches or changes something. */
const lately = new Map<string, {at: number, answer: Promise<unknown>}>()
function soon<T>(path: string, most = 12e4) {
  const had = lately.get(path)
  if (had && Date.now() - had.at < most) return had.answer as Promise<T>
  const answer = api<T>(path)
  if (lately.size > 300) lately.clear()
  lately.set(path, {at: Date.now(), answer}); answer.catch(() => { if (lately.get(path)?.answer === answer) lately.delete(path) })
  return answer
}
function outOfDate() { lately.clear(); copies.clear() }

// ---------- pieces
const ICONS = {remote: "M9 2.5h6A2.5 2.5 0 0 1 17.5 5v14a2.5 2.5 0 0 1-2.5 2.5H9A2.5 2.5 0 0 1 6.5 19V5A2.5 2.5 0 0 1 9 2.5zM12 9.6a2.1 2.1 0 1 0 0-4.2 2.1 2.1 0 0 0 0 4.2zM10.3 13.5h.01M13.7 13.5h.01M10.3 17h.01M13.7 17h.01",
  spark: "M10.5 4.5c.7 4.2 2.3 5.8 6.5 6.5-4.2.7-5.8 2.3-6.5 6.5C9.8 13.300 8.200 11.700 4 11c4.200-.7 5.800-2.300 6.500-6.500zM18 3.500c.3 1.700.9 2.300 2.600 2.600-1.700.3-2.300.9-2.600 2.600-.3-1.700-.9-2.300-2.600-2.600 1.700-.3 2.300-.9 2.600-2.600zM17.500 16c.3 1.500.8 2 2.300 2.300-1.500.3-2 .8-2.300 2.300-.3-1.500-.8-2-2.300-2.300 1.500-.3 2-.8 2.300-2.300z",
  dice: "M6.5 4h11A2.5 2.5 0 0 1 20 6.5v11a2.5 2.5 0 0 1-2.5 2.5h-11A2.5 2.5 0 0 1 4 17.5v-11A2.5 2.5 0 0 1 6.5 4zM8.5 8.5h.01M15.5 8.5h.01M12 12h.01M8.5 15.5h.01M15.5 15.5h.01", chat: "M6 5h12a2.5 2.5 0 0 1 2.5 2.5v6A2.5 2.5 0 0 1 18 16h-6l-4.5 3.5V16H6a2.5 2.5 0 0 1-2.5-2.5v-6A2.5 2.5 0 0 1 6 5zM8 9.5h8M8 12.5h5", download: "M12 4.5v10.5M7.5 11l4.5 4.5 4.5-4.5M5 19.5h14", lock: "M7 10.5h10a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2zM8 10.5V8a4 4 0 0 1 8 0v2.5", calendar: "M6 5.5h12a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-10a2 2 0 0 1 2-2zM4 10h16M8.5 3.5v4M15.5 3.5v4M8 13.5h.01M12 13.5h.01M16 13.5h.01M8 16.5h.01M12 16.5h.01", wide: "M5 6h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2zM8.5 9.8 6.3 12l2.2 2.2M15.5 9.8l2.2 2.2-2.2 2.2M6.3 12h11.4", bookmark: "M7 4.5h10a1 1 0 0 1 1 1v14l-6-4.5-6 4.5v-14a1 1 0 0 1 1-1z", star: "m12 4 2.5 5.2 5.7.8-4.1 4 1 5.7-5.1-2.7-5.1 2.7 1-5.7-4.1-4 5.7-.8z", unseen: "M12 3.8a8.2 8.2 0 1 0 0 16.4 8.2 8.2 0 0 0 0-16.4z", cast: "M4 8.5v-2a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2h-4M4 12.5a7 7 0 0 1 7 7M4 16a3.5 3.5 0 0 1 3.5 3.5M4 19.5h.01", phone: "M8.5 3.5h7a2 2 0 0 1 2 2v13a2 2 0 0 1-2 2h-7a2 2 0 0 1-2-2v-13a2 2 0 0 1 2-2zM11 17.5h2", check: "m5 12.5 4.5 4.5L19 7.5", words: "M5 5.5h14a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-9a2 2 0 0 1 2-2zM6.5 11.5h4M13.5 11.5h4M6.5 14.8h7M16.5 14.8h1", chapters: "M4 6.5h16M4 12h9M4 17.5h9M16.5 11.5v6l4.5-3z", dots: "M5.5 12h.01M12 12h.01M18.5 12h.01", speed: "M4.5 18a9 9 0 1 1 15 0M12 13.5l4.5-2.5", small: "M9.5 4v5.5H4M14.5 4v5.5H20M9.5 20v-5.5H4M14.5 20v-5.5H20", float: "M5.5 5.5h13a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2v-9a2 2 0 0 1 2-2zM12.5 12h5v3.5h-5z", keys: "M4.5 6.5h15a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2h-15a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2zM6.5 10.5h.01M10 10.5h.01M13.5 10.5h.01M17 10.5h.01M8 14h8", gauge: "M4.5 18a9 9 0 1 1 15 0M12 13.5l3.5-4", log: "M6.5 3.5h11a2 2 0 0 1 2 2v13a2 2 0 0 1-2 2h-11a2 2 0 0 1-2-2v-13a2 2 0 0 1 2-2zM8.5 8.5h7M8.5 12h7M8.5 15.5h4", picture: "M5.5 4.5h13a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2v-11a2 2 0 0 1 2-2zM4 16l4.5-4.5 4 4 2.5-2.5 5 5M15.5 8.5h.01", save: "M12 4v11M7.5 10.5 12 15l4.5-4.5M4.5 19.5h15", load: "M12 15V4M7.5 8.5 12 4l4.5 4.5M4.5 19.5h15", about: "M12 3.5a8.5 8.5 0 1 0 0 17 8.5 8.5 0 0 0 0-17zM12 11v5M12 7.8h.01", settings: "M12 15.2a3.2 3.2 0 1 0 0-6.4 3.2 3.2 0 0 0 0 6.4zM10.2 3.5h3.6l.5 2.5 1.7 1 2.4-.8 1.8 3.1-1.9 1.7v2l1.9 1.7-1.8 3.1-2.4-.8-1.7 1-.5 2.5h-3.6l-.5-2.5-1.7-1-2.4.8-1.8-3.1L5.7 13v-2L3.8 9.3l1.8-3.1 2.4.8 1.7-1z", look: "M12 3.5a8.5 8.5 0 1 0 0 17c1.3 0 1.8-.9 1.5-1.9-.4-1.4.4-2.6 1.9-2.6h1.6a3.5 3.5 0 0 0 3.5-3.5c0-5-3.8-9-8.5-9zM8 11h.01M11 7.5h.01M15.5 8.5h.01", video: "M12 3.5a8.5 8.5 0 1 0 0 17 8.5 8.5 0 0 0 0-17zM10.3 8.8v6.4l5-3.2z", up: "m6 14.5 6-6 6 6", down: "m6 9.5 6 6 6-6", key: "M8 15.5a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM12 11.5h9M18 11.5V15M15 11.5V14", server: "M6 4.5h12a2 2 0 0 1 2 2V9a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6.5a2 2 0 0 1 2-2zM6 13h12a2 2 0 0 1 2 2v2.5a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V15a2 2 0 0 1 2-2zM8 7.75h.01M8 16.25h.01", library: "M7.5 4.5h11a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-11a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2zM11.5 8v5l4-2.5zM3 8.5v9A2 2 0 0 0 5 19.5h11", search: "M10.5 17a6.5 6.5 0 1 0 0-13 6.5 6.5 0 0 0 0 13zM15.5 15.5 20.5 20.5", home: "M4 11.5 12 5l8 6.5V19a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 4 19zM9.5 20v-5.5h5V20", movie: "M6 4.5h12A2.5 2.5 0 0 1 20.5 7v10a2.5 2.5 0 0 1-2.5 2.5H6A2.5 2.5 0 0 1 3.5 17V7A2.5 2.5 0 0 1 6 4.5zM8 4.5v15M16 4.5v15M3.5 12h17",
  stack: "m12 4 8.5 4.200-8.500 4.200-8.500-4.200zM3.500 12.200l8.500 4.200 8.500-4.200M3.500 16.200l8.500 4.200 8.500-4.200", show: "M5.5 7h13A2.5 2.5 0 0 1 21 9.5v8a2.5 2.5 0 0 1-2.5 2.5h-13A2.5 2.5 0 0 1 3 17.5v-8A2.5 2.5 0 0 1 5.5 7zM8.5 3.5 12 7l3.5-3.5", activity: "M4 14v-4M8.5 18V6M13 15V9M17.5 20V4M21.5 13v-2",
  account: "M12 12.5a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4.5 20.5a7.5 7.5 0 0 1 15 0", back: "m14.5 5-7 7 7 7", next: "m9.5 5 7 7-7 7", play: "M8 5.2v13.6a.8.8 0 0 0 1.2.7l11-6.8a.8.8 0 0 0 0-1.4l-11-6.8A.8.8 0 0 0 8 5.2z",
  pause: "M8 5v14M16 5v14", people: "M9 11.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM2.5 19.5a6.5 6.5 0 0 1 13 0M16 4.8a3.5 3.5 0 0 1 0 6.4M18 14a6.5 6.5 0 0 1 3.5 5.5", again: "M4 12a8 8 0 1 0 2.5-5.8M4 4v4.5h4.5",
  mail: "M5.5 5.5h13A2 2 0 0 1 20.5 7.5v9a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2v-9a2 2 0 0 1 2-2zM4 7.5l8 5.5 8-5.5", plus: "M12 5v14M5 12h14", link: "M10 14a4 4 0 0 0 5.7 0l3-3A4 4 0 0 0 13 5.3l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1",
  close: "M6 6l12 12M18 6 6 18", sound: "M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM16 9a4.5 4.5 0 0 1 0 6M18.8 6.5a8 8 0 0 1 0 11", muted: "M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM16.5 9.5l5 5M21.5 9.5l-5 5", full: "M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5",
  rewind: "M4 12a8 8 0 1 0 2.5-5.8M4 4v4.5h4.5M10 9.5v5.5M13 11v2.5a1.5 1.5 0 0 0 3 0V11a1.5 1.5 0 0 0-3 0z", forward: "M20 12a8 8 0 1 1-2.5-5.8M20 4v4.5h-4.5M8 10.1a1.45 1.45 0 1 1 1 2.1 1.45 1.45 0 1 1-1.1 2.3M12.4 11v2.5a1.5 1.5 0 0 0 3 0V11a1.5 1.5 0 0 0-3 0z"}
type Icon = keyof typeof ICONS
function icon(name: Icon) {
  const [svg, path] = (["svg", "path"] as const).map(t => document.createElementNS("http://www.w3.org/2000/svg", t))
  svg.setAttribute("viewBox", "0 0 24 24"); svg.setAttribute("aria-hidden", "true"); path.setAttribute("d", ICONS[name]); svg.append(path)
  if (name === "play") svg.setAttribute("class", "solid")
  return svg
}
/** The arrow that goes round a number of seconds. */
function skipIcon(by: number) {
  const usual = by === -10 ? "rewind" : by === 30 ? "forward" : ""
  if (usual) return icon(usual)
  const svg = icon(by < 0 ? "rewind" : "forward"), n = document.createElementNS("http://www.w3.org/2000/svg", "text")
  svg.firstElementChild!.setAttribute("d", by < 0 ? "M4 12a8 8 0 1 0 2.5-5.8M4 4v4.5h4.5" : "M20 12a8 8 0 1 1-2.5-5.8M20 4v4.5h-4.5")
  for (const [k, v] of Object.entries({x: "12", y: "14.9", "text-anchor": "middle", "font-size": "7.6", "font-weight": "700", fill: "currentColor", stroke: "none"})) n.setAttribute(k, v)
  n.textContent = String(Math.abs(by)); svg.append(n)
  return svg
}
const skipsBack = () => prefs.back ?? 10, skipsAhead = () => prefs.ahead ?? 30
/** Where to go on from: a little earlier, for who wants that. */
const early = (at: number) => Math.max(0, at - (prefs.rewind ?? 0))
const round = (name: Icon, ariaLabel: string, onclick?: () => unknown) => el("button", {className: "round", ariaLabel, title: ariaLabel, onclick}, icon(name))
function itemLink(i: {server: string, id: string, also?: Card["also"]}) {
  if (i.also) standIns.set(keyOf(i), i.also)
  return `#/item/${i.server}/${encodeURIComponent(i.id)}`
}
const facts = (...list: (string | false | undefined)[]) => el("p", {className: "facts"}, ...list.filter((t): t is string => !!t).map(t => el("span", {}, t)))
/** How to get each server's pictures without Mizly in between, by size. Mizly only says it for someone's own servers. */
let pictures: Record<string, Record<string, string>> = {}
/** Someone's own Plex servers, and where in the same home each may be. Only for the apps. */
let homes: Record<string, Homely> = {}
const fine = new Set<string>()   // servers that gave a picture before, so one that's missing there is really missing
const misses: Record<string, number> = {}   // posters that didn't come from a server. Some titles have none, so one says little
/** Finds out which servers this browser gets pictures from by itself. Nothing waits long for it: until it's known, they come through Mizly. */
async function findPictures() {
  const {pictures: all, homes: found} = await api<{pictures: typeof pictures, homes: typeof homes}>("/api/pictures" + (HOME ? "?home" : "")).catch(() => ({pictures: {}, homes: {}}))
  pictures = {}; homes = found
  mayLook().then(may => { if (may) for (const h of Object.values(homes)) HOME?.home(h) })   // looks ahead, so nobody waits for it when a film starts
  await Promise.all(Object.entries(all).map(async ([server, sizes]) => { if (await reachable(sizes[""])) pictures[server] = sizes }))
}
let picturesOf = "", finding: Promise<void> | null = null
/** Once per person, and again after their servers changed. */
const knowPictures = () => { if (me && picturesOf !== me.id) { picturesOf = me.id; finding = findPictures() } return finding }
// A browser draws a broken picture where one didn't come. Here it's only empty, until another try brings it.
for (const how of ["error", "load"]) document.addEventListener(how, e => { if (e.target instanceof HTMLImageElement) e.target.classList.toggle("none", how === "error") }, true)
function showPicture(img: HTMLImageElement, server: string, id: string, size = "") {
  const at = pictures[server]?.[sharper(size)] ?? pictures[server]?.[size]
  if (!at) { img.src = picture(server, id, size); return img }
  img.addEventListener("load", () => fine.add(server), {once: true})
  img.addEventListener("error", e => { if (fine.has(server)) return; e.stopImmediatePropagation(); if (!size && (misses[server] = (misses[server] ?? 0) + 1) > 2) delete pictures[server]; img.src = picture(server, id, size) }, {once: true})
  img.src = at.replace("PICTURE", encodeURIComponent(id))
  return img
}
const picture = (server: string, id: string, size = "") => { size = sharper(size); return `/poster?server=${server}&id=${encodeURIComponent(id)}${size && "&size=" + size}` }
/** The same size with more in it, where the screen can show that: most phones, and large screens. An older app has only the usual ones. */
function sharper(size: string) {
  const dots = devicePixelRatio || 1, wide = size === "wide" ? Math.max(innerWidth, Math.min(innerHeight, 700) * 16 / 9) * dots : 0, tall = wide ? wide > 1300 : size === "card" || size === "still" ? dots >= 1.25 : !size && posterSize() * dots > 170
  if (!tall || !store.get("sharp") || (navigator as {connection?: {saveData?: boolean}}).connection?.saveData) return size
  return size + (wide > 1950 && innerWidth >= 1000 && +store.get("sharp")! > 2 ? "3" : "2")
}
const seen_ = new Set<string>()   // pictures that were on the screen before
/** One that comes in for the first time fades in. One that was here already is there at once, also when the page is drawn again. */
function softly(img: HTMLImageElement) {
  if (seen_.has(img.src)) { img.decoding = "sync"; img.loading = "eager"; return img }
  img.classList.add("coming")
  const here = () => { seen_.add(img.src); img.classList.remove("coming") }
  img.addEventListener("load", here)
  img.addEventListener("error", () => img.classList.remove("coming"))
  return img
}
// A picture that falls back to the poster, then to the title in words.
function art(i: Card, size = "", id = i.poster) {
  const img = softly(showPicture(el("img", {alt: "", loading: "lazy"}), i.server, id, size))
  img.onerror = () => { if (!size) return img.replaceWith(el("span", {}, i.title)); size = ""; showPicture(img, i.server, i.poster) }
  return el("div", {className: "art"}, img, ...(i.percent ? [el("i", {style: `width:${i.percent}%`})] : []), ...(i.sharp && prefs.labels !== false && size !== "still" ? [el("small", {className: "sharp", translate: false}, el("i", {}, i.sharp), ...(i.sound ? [el("i", {}, i.sound)] : []))] : []), ...(i.seen && !i.percent ? [el("b", {className: "seen", title: "Watched"}, icon("check"))] : []))
}
const card = (i: Card, server?: boolean) => withMenu(el("a", {className: "card", href: itemLink(i)}, art(i), el("b", {}, i.title), facts(i.code, i.sub, server && i.serverName)), i, i => art(i))
const wideCard = (i: Card) => withMenu(el("a", {className: "card wide", href: itemLink(i)}, art(i, "card"), el("b", {}, i.title), facts(i.code, i.sub)), i, i => art(i, "card"))
const grid = (items: Card[], server?: boolean) => el("div", {className: "grid"}, ...items.map(i => card(i, server)))
/** A list that can hold thousands. It's in blocks of whole rows, because a browser lays out everything in a block again for each row that comes into view. */
function longGrid() {
  const whole = el("div", {className: "blocks"}), cards: HTMLElement[] = []
  let most = Infinity   // in one block. How many go in a row is only known once it's on the page
  const add = (c: HTMLElement) => { let last = whole.lastElementChild; if (!last || last.children.length >= most) whole.append(last = el("div", {className: "grid"})); last.append(c) }
  new ResizeObserver(() => {
    const row = whole.firstElementChild && getComputedStyle(whole.firstElementChild).gridTemplateColumns.split(" ").length
    if (!row || !whole.isConnected || row * 8 === most) return
    const on = document.activeElement as HTMLElement | null
    most = row * 8
    if (whole.children.length < 2 && cards.length <= most) return
    whole.replaceChildren(); cards.forEach(add)
    if (on && whole.contains(on)) on.focus({preventScroll: true})
  }).observe(whole)
  return {whole, put(n: number, c: HTMLElement) { cards[n] ? cards[n].replaceWith(c) : add(c); cards[n] = c }, clear() { cards.length = 0; whole.replaceChildren() }}
}
function shelf(r: Shelf, many: boolean) {
  const from = !TV && home?.libraries.find(l => r.title === "Recently Added in " + l.title && (!r.serverName || l.serverName === r.serverName)), name = el("h2", {}, r.title)
  const row = el("div", {className: "row"}, ...r.items.map(i => r.title === "Continue Watching" || prefs.rows === "wide" ? wideCard(i) : card(i)))
  const [back, next] = ([["back", "Scroll back", -1], ["next", "Scroll forward", 1]] as const).map(([name, label, way]) =>
    round(name, label, () => row.scrollBy({left: way * row.clientWidth * .8, behavior: "smooth"})))
  const ends = () => { back.disabled = row.scrollLeft < 5; next.disabled = row.scrollLeft + row.clientWidth > row.scrollWidth - 5 }
  row.onscroll = ends; new ResizeObserver(ends).observe(row)
  return el("section", {ariaLabel: r.title}, el("div", {className: "head"}, ...(r.title === "Continue Watching" ? [el("i", {className: "dot"}, icon("play"))] : []), from ? el("a", {className: "to-all", href: libraryLink(from)}, name, icon("next")) : name, ...(many && r.serverName ? [el("small", {}, r.serverName)] : []), ...(from ? [el("a", {className: "explore", href: libraryLink(from)}, "Explore all")] : []), back, next), row)
}
function avatar(name: string) {
  const hue = [...name].reduce((n, c) => (n * 31 + c.codePointAt(0)!) % 360, 7)
  return el("div", {className: "avatar", title: name, style: `--h:${hue}`}, [...name.trim()][0]?.toUpperCase() ?? "?")
}
// Servers that want a new sign-in get one banner. The rest say what's wrong.
function expired(errors: Problem[]) {
  const out = errors.filter((e, n) => e.expired && errors.findIndex(x => x.server === e.server) === n), kinds = new Set(out.map(e => e.expired))
  return out.length ? [el("div", {className: "banner", role: "alert"}, icon("key"), el("span", {}, `Session expired for ${out.length === 1 ? out[0].server : out.length + " servers"}`), el("a", {className: "main", href: kinds.size === 1 ? "#/connect/" + out[0].expired : "#/connect"}, "Sign in again"))] : []
}
/** Anything that went wrong, on pages that only have this to say about it. */
const troubles = (errors: Problem[]) => [...expired(errors), ...problems(errors)]
/** Without a single library because nothing answered, a page can't say there's nothing. */
function mustReach() {
  const {libraries, errors} = home!
  if (libraries.length || !errors.length) return
  const out = errors.every(e => e.expired)
  if (!out) home = null   // they are only out of reach, not gone
  throw failure(out ? errors[0].error : "Couldn't reach the server", 502)
}
const problems = (errors: Problem[]) => [...lookHere(errors), ...[...new Set(errors.filter(e => !e.expired && !(e.at && HOME)).map(e => `${e.server}: ${e.error}`))].map(t => el("p", {className: "bad"}, t))]
const looked = new Set<string>()   // once per visit, so nobody is asked again and again
/** A server that only answers at home, while none of the person's screens is there. This one may be, so it looks by itself. */
function lookHere(errors: Problem[]) {
  if (!HOME) return []
  return errors.filter((e, n) => e.at && errors.findIndex(x => x.at === e.at) === n).map(e => {
    const says = el("p", {className: "dim", role: "status"})
    const lost = async () => {
      const state = OWN ? "app" : await lookState(), app = `It shows up here while the Mizly app is open at home`
      says.textContent = state === "app" ? `${e.server} isn't answering. Check that it's on and that this device is on the same network`
        : state === "denied" ? `This browser blocks Mizly from ${e.server}. To allow it, click the icon left of the address and turn on local network access`
        : state === "granted" ? `This browser may look on your network, but ${e.server} didn't answer it. ${app}`
        : state === "prompt" ? `This browser hasn't allowed Mizly to look for ${e.server}. Refresh the page and try again` : `This browser can't open servers at home. Use Chrome, Edge or the Mizly app for ${e.server}. ${app}`
    }
    const look = () => {
      looked.add(e.at!); says.textContent = `Looking for ${e.server} on this network. If your browser asks, choose Allow`
      const looking = e.type === "plex" ? Promise.resolve(null) : HOME.who(e.at!).catch(() => null)   // a page can't read what Plex answers
      looking.then(found => { if (!found) return lost(); if (says.isConnected) { forgetHome(); route() } })
    }
    if (looked.has(e.at!)) lost()
    else mayLook().then(may => may ? look() : says.replaceChildren(`${e.server} only answers at home. `, el("button", {type: "button", onclick: () => { store.set("home-ok", "1"); look() }}, "Look on this network")))
    return says
  })
}
const clock = (s: number) => [s / 3600, s / 60 % 60, s % 60].map(n => String(Math.floor(n)).padStart(2, "0")).join(":").replace(/^00:0?/, "").replace(/^0(\d:\d\d:)/, "$1")

// The whole interface takes its color from the artwork in view: the glow, the progress bars, what's selected.
function tint(img?: HTMLImageElement, around = false) {   // around: only what's behind everything
  const root = document.documentElement.style
  if (!img || prefs.color === false) { for (const name of ["--glow", "--tint", "--art"]) root.removeProperty(name); return }
  try {
    const c = el("canvas", {width: 24, height: 24}).getContext("2d", {willReadFrequently: true})!
    c.drawImage(img, 0, 0, 24, 24)
    root.setProperty("--art", `url(${c.canvas.toDataURL()})`)   // so small that stretching it is most of the blur
    const px = c.getImageData(0, 0, 24, 24).data, bins = Array.from({length: 18}, () => [0, 0, 0])
    for (let n = 0; n < px.length; n += 4) {
      const [r, g, b] = [px[n] / 255, px[n + 1] / 255, px[n + 2] / 255], top = Math.max(r, g, b), d = top - Math.min(r, g, b)
      if (d < .12) continue   // greys say nothing about color
      const hue = 60 * (top === r ? ((g - b) / d + 6) % 6 : top === g ? (b - r) / d + 2 : (r - g) / d + 4), bin = bins[Math.floor(hue / 20) % 18]
      bin[0] += d; bin[1] += d * hue; bin[2] += d * d / top
    }
    const best = bins.reduce((a, b) => b[0] > a[0] ? b : a)
    if (best[0] < 6) { root.removeProperty("--glow"); root.removeProperty("--tint"); return }
    const hue = Math.round(best[1] / best[0]), vivid = Math.round(Math.min(.85, .35 + best[2] / best[0]) * 100)
    root.setProperty("--glow", `hsl(${hue} ${vivid}% 32%)`); if (!around) root.setProperty("--tint", `hsl(${hue} ${vivid}% 78%)`)
  } catch { tint() }
}
// The artwork behind a title, loaded: wide if there is one, otherwise the poster out of focus.
async function scene(i: Card) {
  for (const size of ["wide", ""]) {
    const img = el("img", {className: size ? "scene" : "scene soft", alt: "", src: picture(i.server, i.poster, size)})   // through Mizly: a page may only read the colors of its own pictures
    try { await img.decode(); if (main.querySelector<HTMLImageElement>(".scene")?.src === img.src) img.classList.add("still"); return img } catch {}   // it is there already, so it doesn't come in once more when the page is drawn again
  }
}
// The last picture and title that were shown, for when the same page is drawn again with everything on it.
let sceneOf: {at: string, img: HTMLImageElement} | null = null, logoOf: {at: string, img: HTMLImageElement} | null = null
function titled(i: Card) {
  const h = el("h1", {}, i.title), at = i.server + "/" + i.poster
  if (logoOf?.at === at) { const again = logoOf.img.cloneNode() as HTMLImageElement; again.classList.add("still"); h.replaceChildren(again); return h }
  // The words wait a moment for the logo, so the one doesn't turn into the other before anyone's eyes.
  const logo = showPicture(el("img", {alt: i.title}), i.server, i.poster, "logo"), say = () => h.classList.remove("coming")
  h.classList.add("coming"); setTimeout(say, 900); logo.addEventListener("error", () => setTimeout(say))
  logo.onload = () => { h.replaceChildren(logo); logoOf = {at, img: logo}; say() }
  return h
}
const KIND = {movie: "Movie", show: "TV show", episode: "TV show"}
const SHORT: Record<string, string> = {"Rotten Tomatoes": "RT", "RT audience": "Audience"}   // four of them fit in one line on a phone
/** Year, length, what it's about and who may see it. */
function about(i: Item) {
  const min = Math.round(i.length / 60), several = new Set(home?.libraries.map(l => l.server)).size > 1
  const seasons = new Set(i.episodes.map(e => e.season).filter(Boolean)).size
  const p = facts(i.kind === "episode" ? KIND.episode : i.sub, !!seasons && plural(seasons, "season", "seasons"), i.kind !== "show" && min > 0 && (min < 60 ? `${min} min` : `${Math.floor(min / 60)} hr ${min % 60} min`), i.genres?.length ? i.genres.slice(0, 2).join(", ") : i.kind !== "episode" && KIND[i.kind], several && i.serverName)
  if (i.rated) p.append(el("span", {className: "rated"}, i.rated))
  for (const t of [i.file && sharpness(i.file.width, i.file.height), i.file?.range]) if (t) p.append(el("span", {className: "spec", translate: false}, t))
  return p
}
const stars = (i: Item) => (i.people ?? []).filter(p => !i.by?.includes(p.name) && !/^(director|writer|producer|composer|creator)$/i.test(p.role)).slice(0, 3).map(p => p.name)
const words = (i: Item, ...kids: Kid[]) => el("div", {className: "words"}, titled(i), ...(i.tagline ? [el("p", {className: "tagline"}, i.tagline)] : []), about(i), ...(i.scores?.length ? [el("p", {className: "facts scores", ariaLabel: "Ratings"}, ...i.scores.map(s => el("span", {title: s.from}, el("b", {}, s.value), " " + (innerWidth < 700 && SHORT[s.from] || s.from))))] : []),
  ...(i.overview || i.code ? [el("p", {className: "about"}, el("span", {}, ...(i.code ? [el("b", {}, [i.code.replace(" ", ", "), i.sub].filter(Boolean).join("  ")), "  "] : []), prefs.spoilers && i.kind === "episode" && !i.seen ? "Hidden until you've watched it" : i.overview))] : []), ...(i.by?.length ? [el("p", {className: "by"}, "Directed by ", el("b", {}, i.by.slice(0, 3).join(", ")))] : []), ...(i.wrote?.length ? [el("p", {className: "by wrote"}, "Written by ", el("b", {}, i.wrote.slice(0, 3).join(", ")))] : []), ...(stars(i).length ? [el("p", {className: "by who"}, "Starring ", el("b", {}, stars(i).join(", ")))] : []), ...kids)
function hero(i: Item, ...kids: Kid[]) {
  const box = el("section", {className: "hero"}, el("button", {type: "button", className: "leave", ariaLabel: "Back", onclick: () => { if (drawn > 1) history.back(); else location.hash = "#/" }}, icon("back")), ...(i.kind === "episode" ? [] : [Object.assign(showPicture(el("img", {className: "beside", alt: ""}), i.server, i.poster), {onerror: (e: Event) => (e.target as Element).remove()})]), words(i, ...kids))
  const at = i.server + "/" + i.poster
  if (sceneOf?.at === at) { sceneOf.img.classList.add("still"); box.prepend(sceneOf.img); tint(sceneOf.img) }
  else scene(i).then(img => { if (img) sceneOf = {at, img}; if (box.isConnected) { if (img) box.prepend(img); tint(img) } })
  return box
}
// The top of the home page: the first few titles, one at a time.
function featured(items: Card[], first?: Item) {
  type Loaded = Promise<[Item, HTMLImageElement | undefined] | null>
  const loaded = new Map<number, Loaded>(), many = items.length > 1
  const load = (n: number): Loaded => loaded.get(n) ?? loaded.set(n, soonItem(items[n].server, items[n].id, items[n].kind).then(async (i): Loaded => [i, await scene(i)]).catch(() => null)).get(n)!
  if (first?.id === items[0].id && first.server === items[0].server) loaded.set(0, scene(first).then((img): [Item, HTMLImageElement | undefined] => [first, img]))
  const stage = el("div", {className: "stage"}), dots: HTMLButtonElement[] = items.map((i, n) => el("button", {ariaLabel: `Show ${i.title}`, onclick: () => go(n)}))
  let at = 0, turn = 0, timer: number | undefined, moving = many && !calm.matches && prefs.featured !== false
  const pause = el("button", {className: "round", onclick: () => { moving = !moving; plan() }})
  const box: HTMLElement = el("section", {className: "hero featured", ariaLabel: "Featured"}, stage, el("div", {className: "pager", hidden: !many}, pause, ...dots))
  function plan() {
    clearTimeout(timer)
    pause.replaceChildren(icon(moving ? "pause" : "play")); pause.ariaLabel = moving ? "Pause slideshow" : "Play slideshow"
    box.classList.toggle("moving", moving)
    if (moving) timer = setTimeout(() => {
      if (!box.isConnected) return
      // Never moves while someone is reading with the mouse, choosing with the keyboard, or watching.
      document.hidden || !$("player").hidden || stage.querySelector(".teaser:not(.gone)") || stage.matches(":focus-within") || matchMedia("(hover: hover)").matches && stage.matches(":hover") ? plan() : go((at + 1) % items.length)
    }, 9000)
  }
  async function go(n: number, first?: boolean): Promise<HTMLElement | null | void> {
    const mine = ++turn, got = await load(n)
    if (mine !== turn || !(first || box.isConnected)) return
    if (!got) return first ? null : void (at = n, plan())
    at = n
    const [i, img] = got
    stage.replaceChildren(...(img ? [img] : []), words(i, ...controls(i)))
    tint(img)
    dots.forEach((d, k) => k === n ? d.setAttribute("aria-current", "true") : d.removeAttribute("aria-current"))
    if (many) load((n + 1) % items.length)
    plan()
    void teaser(stage, i, () => mine === turn).then(played => { if (played && mine === turn && box.isConnected && moving) void go((at + 1) % items.length) })
    return box
  }
  let from: Touch
  box.addEventListener("touchstart", e => { from = e.touches[0] }, {passive: true})
  box.addEventListener("touchend", e => {
    const dx = e.changedTouches[0].clientX - from.clientX, dy = e.changedTouches[0].clientY - from.clientY
    if (many && Math.abs(dx) > 50 && Math.abs(dx) > 2 * Math.abs(dy)) go((at + (dx < 0 ? 1 : items.length - 1)) % items.length)
  }, {passive: true})
  return go(0, true)
}
const LANGUAGES: Record<string, string> = {eng: "English", jpn: "Japanese", spa: "Spanish", fre: "French", ger: "German", ita: "Italian", por: "Portuguese", kor: "Korean", chi: "Chinese"}
const speaks = (track: Track, want: string) => (({fra: "fre", deu: "ger", zho: "chi"} as Record<string, string>)[track.lang] ?? track.lang) === want
const preferred = (tracks: Track[], want?: string) => want === "off" ? null : tracks.find(t => want && speaks(t, want)) ?? tracks.find(t => t.default)
/** What somebody chose by hand for a show, on this device. Its other episodes have that too, also next week. */
type Chosen = {audio?: Pick<Track, "lang" | "label">, sub?: Pick<Track, "lang" | "label"> | null}
const chosen = (): Record<string, Chosen> => { try { return JSON.parse(store.get("chosen")!) ?? {} } catch { return {} } }
function rememberTracks(i: Item, now: Partial<Tracks>) {
  if (i.kind !== "episode") return
  const key = i.title.toLowerCase(), {[key]: was, ...rest} = chosen(), words = (all: Track[], id?: string | null) => { const t = all.find(t => t.id === id); return t && {lang: t.lang, label: t.label} }
  const next: Chosen = {...was, ...(now.audio && {audio: words(i.audio, now.audio)}), ...(now.sub !== undefined && {sub: words(i.subs, now.sub) ?? null})}
  store.set("chosen", JSON.stringify(Object.fromEntries([...Object.entries(rest).slice(-200), [key, next]])))
}
function usualTracks(i: Item): Tracks {
  const mine = i.kind === "episode" ? chosen()[i.title.toLowerCase()] : undefined, again = (all: Track[], t?: Chosen["sub"]) => t && (all.find(x => x.label === t.label) ?? all.find(x => x.lang === t.lang))
  return {audio: (i.audio.length > 1 && (again(i.audio, mine?.audio) ?? preferred(i.audio, prefs.audio))?.id) || null, sub: mine?.sub === null ? null : (again(i.subs, mine?.sub) ?? preferred(i.subs, prefs.subs))?.id ?? null, ...(i.version && {file: i.version})}
}
const titleOf = (i: Item) => [i.title, i.code, i.sub].filter(Boolean).join("  ")
function controls(i: Item, chooseTracks?: boolean) {
  if (i.kind === "show") return [el("div", {className: "acts"}, el("a", {className: "main", href: itemLink(i)}, "See episodes"))]
  const usually = usualTracks(i), pick = (label: string, tracks: Track[], want: string | null, none?: boolean) => {
    const chosen = tracks.find(t => t.id === want) ?? (none ? undefined : tracks.find(t => t.default))
    return el("select", {ariaLabel: label}, ...(none ? [el("option", {value: ""}, "Off")] : []), ...tracks.map(t => el("option", {value: t.id, selected: t === chosen}, t.label)))
  }
  const audio = pick("Audio", i.audio, usually.audio), sub = pick("Subtitles", i.subs, usually.sub, true)
  const choice = () => ({server: i.server, id: i.id, audio: audio.value || null, sub: sub.value || null, ...(i.version && {file: i.version})})
  const title = titleOf(i)
  if (chooseTracks) {
    const page = visit, soon = () => setTimeout(() => { if (page === visit && $("player").hidden) prepare(choice(), early(at)) }, 250)
    // Not for a different soundtrack: some servers would remember that choice before anyone pressed Play.
    const usual = () => !audio.value || audio.value === (i.audio.find(t => t.default) ?? i.audio[0])?.id
    audio.onchange = sub.onchange = e => { rememberTracks(i, e.target === audio ? {audio: audio.value} : {sub: sub.value || null}); usual() ? soon() : unprepare() }
    if (usual()) soon()
  }
  const play = el("button", {className: "main"}), again = round("again", "Restart"), ends = el("small", {className: "ends"})   // when it would, if it started now
  let at = 0
  const stopped = (where: number) => {
    at = Math.floor(where)
    const left = Math.ceil((i.length - at) / 60), time = left >= 60 ? `${Math.floor(left / 60)} hr ${left % 60} min left` : `${left} min left`, partly = !!at && i.length > at
    play.ariaLabel = partly ? `Resume, ${time}` : null
    play.replaceChildren(icon("play"), ...(partly ? [el("i", {className: "mini"}, el("i", {style: `width:${at / i.length * 100}%`})), time] : ["Play"]))
    again.hidden = !chooseTracks || !at
    ends.textContent = i.length ? `Ends ${new Date(Date.now() + (i.length - (partly ? at : 0)) * 1000).toLocaleTimeString([], {hour: "numeric", minute: "2-digit"})}` : ""
  }
  stopped(i.resume)
  if (chooseTracks) copiesOf(i).then(all => { const far = Math.max(0, ...all.filter(c => sameLength(c, i)).map(c => c.resume)); if (far > at && $("player").hidden) stopped(far) })   // they may have watched on there
  const partying = hosting ? "Pick for the room" : "Watch together", party: HTMLButtonElement = chooseTracks ? Object.assign(labelled("people", partying, () => {}), {className: "labelled party"}) : el("button", {}, icon("people"), partying)
  play.onclick = () => openPlayer(title, choice(), early(at), i).catch(playerFail)
  again.onclick = () => openPlayer(title, choice(), 0, i).catch(playerFail)
  party.onclick = async () => {
    party.disabled = true
    const {audio, sub} = choice()
    try { await together(i, {audio, sub}) } catch (e) { toast(reason(e)) }
    party.disabled = false
  }
  if (!chooseTracks) return [el("div", {className: "acts"}, play, ...(me?.kids ? [] : [party]))]
  const {row, dress} = titleTools(i, ...(me?.kids ? [] : [party]))
  onWatched = (id, where) => { if (id === i.id) stopped(where) }
  onMarked = (id, seen) => { if (id === i.id) { i.seen = seen; dress(); stopped(0) } }
  return [el("div", {className: "acts"}, play, again, ends), row, specs(i, audio, sub)]
}

// ---------- lists and sheets, for everything that isn't watching
const group = (...rows: Kid[]) => el("div", {className: "group"}, ...rows)
function line({lead, title, sub, href, onclick, trail}: {lead?: Node, title: string, sub?: string, href?: string, onclick?: (() => unknown) | null, trail?: Node}) {
  const inside = [...(lead ? [lead] : []), el("span", {}, el("b", {}, title), ...(sub ? [el("small", {}, sub)] : [])), ...(trail ? [trail] : []), ...(href || onclick ? [icon("next")] : [])]
  return href ? el("a", {href, ...(href.startsWith("http") && {target: "_blank", rel: "noopener"})}, ...inside) : onclick ? el("button", {type: "button", onclick}, ...inside) : el("div", {}, ...inside)
}
const badge = (kind: ServerType) => el("i", {className: "badge of-" + kind}, KINDS[kind][0][0])
function paper(title: string, ...kids: Kid[]) {
  const box: HTMLDialogElement = el("dialog", {ariaLabel: title}, el("div", {className: "head"}, el("h2", {}, title), round("close", "Close", () => box.close())), ...kids)
  box.onclick = e => { if (e.target === box) box.close() }
  box.onclose = () => box.remove()
  return box
}
function sheet(title: string, ...kids: Kid[]) {
  const box = paper(title, ...kids)
  document.body.append(box); box.showModal()
  return box
}
// Asks again on the button itself before doing something that can't be undone.
function sureButton(label: string, sure: string, act: () => unknown) {
  const b: HTMLButtonElement = el("button", {type: "button", className: "danger", onclick: () => { if (b.dataset.sure) return act(); b.dataset.sure = "yes"; b.textContent = sure }, onblur: () => { delete b.dataset.sure; b.textContent = label }}, label)
  return b
}
function linkBox(about: string, url: string) {
  const send: HTMLButtonElement = el("button", {type: "button", className: "main", onclick: async () => {
    if (navigator.share) return navigator.share({url}).catch(() => {})
    try { await navigator.clipboard.writeText(url); send.textContent = "Copied" } catch { getSelection()?.selectAllChildren(code) }
  }}, icon("link"), "share" in navigator ? "Share link" : "Copy link"), code: HTMLElement = el("code", {}, url)
  return [el("p", {}, about), code, send]
}
// A form that says what went wrong, if anything did.
function form(kids: Kid[], label: string, submit: () => Promise<unknown>) {
  const note = el("p", {role: "status"}), button = el("button", {className: "main"}, label)
  const f = el("form", {className: "form"}, ...kids, button, note)
  f.onsubmit = async e => {
    e.preventDefault(); button.disabled = true; note.className = ""; note.textContent = "Checking…"
    try { await submit(); note.textContent = "" } catch (err) { note.className = "bad"; note.textContent = reason(err) }
    button.disabled = false
  }
  return f
}
type Field = HTMLLabelElement & {input: HTMLInputElement}
function field(label: string, props: Props<HTMLInputElement>, hint?: string): Field {
  const input = el("input", {required: true, ...props})
  return Object.assign(el("label", {}, label, input, ...(hint ? [el("small", {}, hint)] : [])), {input})
}

// ---------- pages
let home: Home | null = null, me: User | undefined
/** This Mizly runs inside the app: nobody else is on it, so there are no accounts, rooms or other screens. */
const alone = () => !!me?.local
const isAdmin = () => !alone() && (me?.role === "owner" || me?.role === "admin")
let prefs: Prefs = {}
try { prefs = JSON.parse(store.get("prefs")!) ?? {} } catch {}   // what this browser saw last, until the account's own arrive
/** A size someone chose, for this kind of screen: large posters on the TV say nothing about their phone. What they chose before there was a difference counts for all. */
const sized = <K extends "poster" | "text">(name: K) => (TV ? name + "TV" : innerWidth < 700 ? name + "Phone" : name) as K
const size_ = (name: "poster" | "text") => prefs[sized(name)] ?? prefs[name]
const posterSize = () => size_("poster") || (TV ? Math.round(innerWidth * .112) : innerWidth < 700 ? 148 : 168)
function applyPrefs() {
  wearTheme(prefs.theme); wearWarm(); wearStyle(); wearLayout(); wearMotion()
  dispatchEvent(new Event("liked"))   // for the small Home that shows choices at once
  document.documentElement.style.setProperty("--poster", posterSize() / 16 + "rem")
  store.set("prefs", JSON.stringify(prefs))
}
let saving: number | undefined
let turned: Partial<Prefs> = {}, replaces = false   // what was changed here and isn't saved yet, and whether that replaces everything
/** Saves only that, so a device that was open all day doesn't take back what was chosen on another one. */
async function savePrefs() {
  const mine = turned, now = {...turned}, theirs = replaces ? {} : await api<Prefs | null>("/api/prefs")
  if (mine !== turned) return   // somebody else uses this device by now
  await api("/api/prefs", {...theirs, ...now}); replaces = false
  for (const k of Object.keys(now) as (keyof Prefs)[]) if (mine[k] === now[k]) delete mine[k]
}
const dropPrefs = () => { clearTimeout(saving); turned = {}; replaces = false; prefs = {} }
function setPref<K extends keyof Prefs>(name: K, value: Prefs[K]) {
  prefs = {...prefs, [name]: value}; applyPrefs(); for (const t of trail) delete t.left
  turned[name] = value
  clearTimeout(saving)
  saving = setTimeout(() => savePrefs().catch(e => toast("Couldn't save: " + reason(e))), 400)
}
function toast(text: string, undo?: () => unknown) {
  note("shown", text)
  document.querySelector(".toast")?.remove()
  const t = el("p", {className: "toast", role: "alert"}, text, ...(undo ? [el("button", {type: "button", onclick: () => { t.remove(); undo() }}, "Undo")] : []))
  const shown = document.fullscreenElement ?? document.body   // in full screen, nothing outside of it shows
  shown.append(t); setTimeout(() => t.remove(), undo ? 8000 : 5000)
}
const libraryKey = (l: Library) => l.server + "/" + l.id
// A person's libraries in their own order, the highest server's first. Ones they haven't placed yet come after that server's others.
function myLibraries(all?: boolean) {
  const order = prefs.order ?? [], place = (l: Library) => { const n = order.indexOf(libraryKey(l)); return n < 0 ? order.length : n }
  return home!.libraries.filter(l => all || !(prefs.hidden ?? []).includes(libraryKey(l))).sort((a, b) => turnOf(a.server) - turnOf(b.server) || place(a) - place(b))
}
let drawSide = () => {}
const menuOnTop = () => prefs.nav ? prefs.nav === "top" : TV
const mizly = el("img", {src: "/icon.svg", alt: ""})   // always the same one: a new one would be empty for a moment each time the page changes
const remoteLine = (className = "") => el("a", {href: "#/", role: "button", className, onclick: e => { e.preventDefault(); $("far").click() }}, icon("remote"), el("span", {}, "Mizly Control"))
const selfLine = (className = "self") => el("a", {href: alone() ? "#/settings/profiles" : "#/settings", className, translate: false}, avatar(me!.name), el("span", {}, me!.name))
/** The wide menu: the libraries, what to discover and their own things, each below its name. The one that folds shows only the pictures until someone points at it.
 *  Nothing in it moves then: the names come next to the pictures, and the libraries, which are last, get theirs below them. */
function inParts(shown: [string, string, Icon][], groups: Library[][], folds: boolean) {
  const to = (at: string, text: string, pic: Icon, more = {}) => el("a", {href: "#/" + at, ...more}, icon(pic), el("span", {}, text))
  const some = (...names: string[]) => shown.filter(([name]) => names.includes(name)).map(l => to(...l)), part = (title: string, links: Node[]) => links.length && !folds ? [el("b", {className: "part"}, title), ...links] : links
  const parts: [string, Node[]][] = [   // in the order of the first of each in the menu they made
    ["lib", folds || !some("lib").length ? [] : [el("a", {href: "#/lib", className: "part"}, "Libraries"), ...groups.map(([l]) => to(libraryLink(l).slice(2), l.title, l.kind, {className: "one", translate: false}))]],
    ["foryou calendar", part("Discover", some("foryou", "calendar", "surprise"))],
    ["watchlist settings/downloads", part("Your stuff", [...some("watchlist"), to("sets/collection", "Collections", "stack"), to("party", "Watch together", "people"), remoteLine(), ...(seerr?.id ? [to("requests", "Requests", "plus")] : []), ...some("settings/downloads")])]]
  const place = ([names]: [string, Node[]]) => { const n = shown.findIndex(([name]) => name && names.split(" ").includes(name)); return n < 0 ? 99 : n }
  const more = folds && some("lib").length ? [...some("lib"), el("div", {className: "folds"}, el("div", {}, ...groups.map(([l]) => el("a", {href: libraryLink(l), className: "one", translate: false}, el("span", {}, l.title)))))] : []
  return [...(folds ? [el("a", {href: "#/", className: "mizly"}, mizly, el("span", {}, "Mizly"))] : []), ...some("", "search"), ...parts.sort((a, b) => place(a) - place(b)).flatMap(([, links]) => links), ...more,
    el("i"), ...some("admin", "settings"), selfLine()]
}
let mayCalendar = false   // an older app has none
/** Who is here and what they like. Quick, because no media server is asked. */
async function loadMe() {
  me = (await api<{user: User} | null>("/api/auth/get-session"))?.user
  if (!me) throw failure("Sign in first", 401)
  const mine = await api<Prefs | null>("/api/prefs")
  prefs = {...!replaces && mine, ...turned}   // a change may still be on its way
  applyPrefs()
  const links: [string, string, Icon][] = me.kids ? [["", "Home", "home"], ["lib", "Libraries", "library"], ["search", "Search", "search"], ["settings", "Profiles", "people"]]
    : [["", "Home", "home"], ["lib", "Libraries", "library"], ["foryou", "For You", "spark"], ["watchlist", "Watchlist", "bookmark"], ["calendar", "Calendar", "calendar"], ["search", "Search", "search"], ["surprise", "Surprise me", "dice"], ...(isAdmin() ? [["admin", "Admin", "gauge"] as [string, string, Icon]] : []), ["settings/downloads", "Downloads", "download"], ["settings", "Settings", "settings"]]
  const draw = drawSide = () => { const groups = home ? sameName(myLibraries()) : [], few = groups.length > 0 && groups.length < 4   // with a menu on top, a few libraries are in it themselves
    const moves = (name: string) => NAV_MAY_GO.some(([n]) => n === name), own = inTurn(links.filter(([name]) => moves(name)), ([name]) => name), list = links.map(l => moves(l[0]) ? own.shift()! : l)   // the others keep their places
    const shown = list.filter(([name]) => (name !== "watchlist" && name !== "calendar" || store.get(name)) && (name !== "surprise" || prefs.surprise) && (name !== "settings/downloads" || mayKeep) && (name !== "search" || TV || me!.kids || prefs.searchTab) && !(name && name !== "settings" && prefs.navOff?.includes(name)))
    const {side} = document.documentElement.dataset, parts = !me!.kids && !!side; $("side").classList.toggle("parts", parts); document.documentElement.toggleAttribute("data-parted", parts)
    if (parts) $("side").replaceChildren(...inParts(shown, groups, side === "open"))
    else $("side").replaceChildren(...shown.flatMap(([name, text, pic]) => name === "lib" && few ? [el("a", {href: "#/lib", className: "not-top"}, icon(pic), text), ...groups.map(([l]) => el("a", {href: libraryLink(l), className: "on-top", translate: false}, icon(l.kind), l.title))]
    : name === "lib" ? [el("a", {href: "#/lib"}, icon(pic), text), ...groups.map(([l]) => el("a", {href: libraryLink(l), className: "in-wide", translate: false}, l.title))]
    : [el("a", {href: "#/" + name, className: me!.kids ? "" : name === "settings" ? "in-rail" : name === "settings/downloads" && menuOnTop() ? "on-phone" : ""}, icon(pic), text)]), ...(me!.kids ? [] : [remoteLine("in-rail"), selfLine("in-rail self")])); $("you").hidden = !!me!.kids; $("you").replaceChildren(avatar(me!.name)); mark() }
  draw(); api<{watchlist?: boolean, calendar?: boolean, downloads?: boolean, cast?: boolean, sharp?: boolean | number}>("/api/version").then(has => { store.set("sharp", has.sharp ? String(+has.sharp) : ""); mayCast = !!has.cast && !TV; void heedCasts(); mayCalendar = has.calendar !== undefined; mayKeep = !!has.downloads; store.set("keeps", mayKeep ? "1" : ""); draw(); for (const name of ["watchlist", "calendar"] as const) if (!!has[name] !== !!store.get(name)) { store.set(name, has[name] ? "1" : ""); draw() } }, () => {}); connectDevices(); knowPictures(); void knowSeerr()
}
let loading: Promise<unknown> | null = null
/** For pages that show what's on the servers. Every server has to answer first, so other pages don't wait for this. */
const wantHome = async () => { home || await loadHome() }
/** Pages that ask at the same time share one answer. */
function loadHome() {
  const mine: Promise<unknown> = loading ??= askHome().finally(() => { if (loading === mine) loading = null })
  return mine
}
async function askHome() {
  const off = String(prefs.off ?? ""), [page] = await Promise.all([api<Home>("/api/home" + (off && "?off=" + off)), loadMe()])
  if (off !== String(prefs.off ?? "")) return askHome()   // turned on or off on another screen
  home = {...page, libraries: page.libraries.filter(isOn), rows: page.rows.map(r => ({...r, items: r.items.filter(isOn)}))}   // an older app gives those of every server
  const hidden = prefs.hidden ?? []
  home.rows = oneRowEach(home.rows.map(r => r.title === "Continue Watching" ? r : {...r, items: r.items.filter(i => !hidden.includes(i.server + "/" + i.library))}).filter(r => r.items.length))
  drawSide()   // the menu can hold the libraries themselves
}
/** Whether this is on a server that they didn't turn off. */
const isOn = ({server}: {server: string}) => !prefs.off?.includes(server)
const libraryLink = (l: Library) => `#/lib/${l.server}/${encodeURIComponent(l.id)}/${l.kind}`
/** The kind, where it's known, lets a show's episodes come sooner. */
const itemAt = (server: string, id: string, kind?: string) => "/api/item?" + new URLSearchParams({server, id, ...(kind && {kind})}), getItem = (server: string, id: string, kind?: string) => api<Item>(itemAt(server, id, kind)).then(rightFile)
const soonItem = (server: string, id: string, kind?: string, most?: number) => soon<Item>(itemAt(server, id, kind), most).then(rightFile)   // for what starts to play, only from seconds ago: it has to know where they stopped
// A title can have several files, such as in 4K and in 1080p. Which one somebody chose stays on this device, because a phone and a TV need different ones.
const filesChosen = (): Record<string, string> => { try { return JSON.parse(store.get("files")!) ?? {} } catch { return {} } }
/** How wide a picture this screen can show. A TV app knows that, and a page on a TV doesn't: it draws smaller than the film. */
const panel = () => (window as {mizlyPanel?: number}).mizlyPanel ?? (TV ? Infinity : Math.max(screen.width, screen.height) * (devicePixelRatio || 1))
function fileFor(i: Item) {
  const all = i.versions ?? [], mine = filesChosen()[keyOf(i)]
  if (all.some(v => v.id === mine)) return mine
  // The smallest that's as sharp as the screen. 4K on a phone only takes longer to start, and many browsers can't show it at all.
  const wide = panel(), want = TV || OWN && !APP || wide > 3000 && !APP && innerWidth > 700 ? wide : 1920, by = [...all].sort((a, b) => a.width - b.width)
  return (by.find(v => v.width >= want * .95) ?? by.find(v => v.width === by.at(-1)!.width))?.id
}
/** What a server says is about its first file. If it's another one that plays, its languages and subtitles count. */
const rightFile = (i: Item): Item | Promise<Item> => { const file = fileFor(i); return !file || file === (i.version ?? i.versions![0].id) ? i : soon<Item>(itemAt(i.server, i.id) + "&" + new URLSearchParams({file}), 15e3).catch(() => i) }
function chooseFile(i: Item, file: string) { const {[keyOf(i)]: _, ...rest} = filesChosen(); store.set("files", JSON.stringify(Object.fromEntries([...Object.entries(rest).slice(-300), [keyOf(i), file]]))); outOfDate(); void route() }
// The home page as this person last saw it. It opens at once, while the servers are asked for a new one.
type Kept = {user: string, page: Home, top?: Item}
let usedAt = 0   // when somebody last did something
for (const e of ["pointerdown", "keydown", "wheel"]) addEventListener(e, () => { usedAt = performance.now() }, {capture: true, passive: true})   // also what the player keeps for itself
const forgetHome = () => { home = loading = null; picturesOf = ""; store.set("home", "") }
async function freshHome(): Promise<Kept> {
  await loadHome()
  const page = home!, first = page.rows[0]?.items[0], now = {user: me!.id, page, top: first && await getItem(first.server, first.id).catch(() => undefined)}
  if (page.rows.length || !page.errors.length) store.set("home", JSON.stringify(now))   // while no server answers, the last good one stays
  return now
}
async function homePage({page: all, top}: Kept) {
  const page = {...all, rows: ownRows(all.rows)}
  const hero = prefs.hero !== false && page.rows.length && (TV ? front : await featured(page.rows[0].items.slice(0, 6), top))   // the page still works without it
  const many = new Set(page.rows.map(r => r.serverName)).size > 1, here = await keptShelf(), first = page.rows[0]?.title === "Continue Watching" ? 1 : 0
  return () => {
    show(...expired(page.errors), ...(hero ? [hero] : []), ...problems(page.errors), ...(!all.rows.length && page.errors.some(e => !e.expired) ? [el("button", {type: "button", onclick: () => { forgetHome(); void route() }}, "Try again")] : []), ...[...page.rows.slice(0, first), ...here, ...page.rows.slice(first)].map(r => shelf(r, many)), ...(all.rows.length && !me?.kids && !TV ? [el("a", {className: "plain adjust", href: "#/settings/home"}, icon("settings"), "Customize Home")] : []))
    if (!page.servers && alone()) {
      frame(false)
      const others = [el("div", {className: "others"})]
      profiles().then(p => others[0].replaceChildren(...othersHere(p)), () => {})
      if (TV) {   // wide, and with something to read from the couch
        document.body.classList.add("welcomes")
        return show(el("div", {className: "first wide"}, el("h1", {}, "Welcome to Mizly"), el("p", {}, "All your media servers in one place"),
          el("div", {}, group(...(Object.entries(KINDS) as [ServerType, [string, string]][]).map(([k, [title, sub]]) => line({lead: badge(k), title, sub, href: "#/connect/" + k}))), ...others),
          el("div", {}, el("div", {className: "hint"}, el("i", {}, icon("phone")), el("b", {}, "Use your phone"), el("p", {}, "Plex only needs a code that you approve on your phone. There's nothing to type here.")), nearby())))
      }
      const [plex, ...rest] = (Object.keys(KINDS) as ServerType[]).map(k => el("a", {href: "#/connect/" + k, className: k === "plex" ? "main" : "plain"}, badge(k), k === "plex" ? "Continue with Plex" : KINDS[k][0]))
      return show(el("div", {className: "gate first"}, logo(), el("h1", {}, "Mizly"), el("p", {}, "All your media servers in one place"), nearby(), plex, el("small", {}, "or connect"), ...rest, ...others))
    }
    if (!all.rows.length && !page.errors.length && !here.length) show(el("div", {className: "empty"}, ...(page.servers ? [el("h1", {}, "Nothing here yet"), ...(prefs.off?.length ? [el("p", {}, "A server is turned off. Turn it on to see its titles."), el("a", {href: "#/settings/servers", className: "main"}, "Media servers")] : [el("p", {}, "Your servers have no movie or show libraries you can see.")])]
      : [el("h1", {}, "Add your first server"), el("p", {}, "Connect Plex, Jellyfin, Emby or Silo, and your movies and shows appear here."), el("a", {href: "#/connect", className: "main"}, icon("plus"), "Add a server")])))
  }
}
// ---------- search
const mySearches = () => "searched " + (me?.id ?? "")   // each profile has its own
const searched = (): string[] => { try { return JSON.parse(store.get(mySearches())!) ?? [] } catch { return [] } }
/** Only what led somewhere, so half a word never comes back. */
main.addEventListener("click", e => { const q = main.querySelector<HTMLInputElement>(".find input")?.value.trim(); if (q && (e.target as Element).closest("a.card")) store.set(mySearches(), JSON.stringify([q, ...searched().filter(o => o.toLowerCase() !== q.toLowerCase())].slice(0, 8))) })
/** Looks on every server at once and tells after each answer, so a slow server never holds up the others. Titles from Home come first of all. */
async function searchAll(q: string, signal: AbortSignal, tell: (items: Card[], errors: Problem[], done: boolean) => void) {
  const low = q.toLowerCase(), found = new Map<string, Card>(), errors: Problem[] = []
  const add = (items: Card[]) => { for (const i of items.filter(isOn)) if (!found.has(i.server + "/" + i.id)) found.set(i.server + "/" + i.id, i) }
  const place = ({title}: Card) => { const at = (" " + title.toLowerCase()).indexOf(" " + low); return at ? at > 0 ? 1 : 2 : 0 }   // starts with it, has a word that does, or neither
  const say = (done: boolean) => { if (!signal.aborted) tell(oneEach([...found.values()]).sort((a, b) => place(a) - place(b)), errors, done) }
  add(home?.rows.flatMap(r => r.items).filter(i => i.kind !== "episode" && i.title.toLowerCase().includes(low)) ?? [])
  say(false)
  const servers = home && !home.errors.length ? [...new Set(home.libraries.map(l => l.server))] : []
  let left = servers.length || 1
  await Promise.all((servers.length ? servers : [""]).map(async server => {
    const d = await api<{items: Card[], errors: Problem[]}>("/api/search?" + new URLSearchParams({q, server}), undefined, signal)
    add(d.items); errors.push(...d.errors); say(!--left)
  }))
}
// The field on top of every page. On a phone it's a round button that grows. TVs have the Search page.
{
  const bar = $("find") as HTMLFormElement, field = bar.querySelector("input")!, list = $("found")
  let last: AbortController | undefined, wait: number | undefined
  const close = () => { clearTimeout(wait); last?.abort(); list.hidden = true }
  const all = (q: string) => { close(); location.hash = "#/search/" + encodeURIComponent(q) }
  const look = async () => {
    const q = field.value.trim(), mine = new AbortController()
    last?.abort(); last = mine
    if (!q) return close()
    try {
      await searchAll(q, mine.signal, (items, errors, done) => {
        const focused = list.contains(document.activeElement) ? (document.activeElement as HTMLAnchorElement).hash : ""
        const several = new Set(items.map(i => i.serverName)).size > 1
        const more = done && !!seerr?.id
        list.replaceChildren(...items.slice(0, 7).map(i => el("a", {href: itemLink(i)}, Object.assign(showPicture(el("img", {alt: "", loading: "lazy"}), i.server, i.poster), {onerror: (e: Event) => { (e.target as Element).classList.add("none") }}), el("span", {}, el("b", {}, i.title), el("small", {}, [i.sub, several && i.serverName].filter(Boolean).join("  "))))),
          ...(done && !items.length ? [el("p", {}, errors.length ? `${errors[0].server}: ${errors[0].error}` : `Nothing found for “${q}”`)] : !done && !items.length ? [el("p", {}, "Searching…")] : []),
          ...(items.length || more ? [el("a", {href: "#/search/" + encodeURIComponent(q), className: "all"}, el("span", {}, el("b", {}, !items.length ? "See if you can request it" : items.length > 7 ? `See all ${items.length}${done ? "" : " so far"}` : "Open the search page")))] : []))
        list.hidden = false
        if (focused) [...list.querySelectorAll("a")].find(a => a.hash === focused)?.focus()
      })
    } catch (e) { if (!mine.signal.aborted) { list.hidden = false; list.replaceChildren(el("p", {className: "bad"}, reason(e))) } }
  }
  bar.prepend(icon("search"))
  field.oninput = () => { clearTimeout(wait); wait = setTimeout(look, 180) }
  addEventListener("hashchange", () => { if (!location.hash.startsWith("#/search") && document.activeElement !== field) field.value = "" })   // the next search starts empty
  field.onfocus = () => { if (field.value.trim() && list.hidden) look() }
  bar.onsubmit = e => { e.preventDefault(); const q = field.value.trim(); field.blur(); all(q) }   // empty: what others like, if there's Seerr
  bar.addEventListener("focusout", e => { if (!bar.contains(e.relatedTarget as Node | null)) close() })
  bar.addEventListener("pointerdown", e => { if (list.contains(e.target as Node)) e.preventDefault() })   // Safari doesn't focus a clicked link, and would close the list first
  bar.addEventListener("keydown", e => {
    if (e.key === "Escape") { if (list.hidden) { field.value = ""; field.blur() } else { field.focus(); close() } return e.preventDefault() }
    const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0
    if (!step || list.hidden) return
    e.preventDefault()
    const stops = [field, ...list.querySelectorAll("a")], at = stops.indexOf(document.activeElement as HTMLInputElement)
    stops[(at + step + stops.length) % stops.length].focus()
  })
  addEventListener("hashchange", close)
  addEventListener("keydown", e => { if (e.key === "/" && !e.ctrlKey && !e.metaKey && !e.altKey && !(e.target as Element).matches("input, select, textarea") && ($("player").hidden || mini) && !document.querySelector("dialog[open]") && field.checkVisibility()) { e.preventDefault(); field.focus(); field.select() } })
}
type Page = (() => void) | void
let clicked: Card | null = null   // the poster that leads to the page that is opening
async function titlePage(server: string, id: string, season?: string, kind?: string): Promise<() => void> {
  const i = await bestCopy(server, id, kind), here = () => { if (i.server !== server || i.id !== id) rename(itemLink(i)) }
  if (i.kind !== "show") return () => { here(); show(hero(i, ...controls(i, true)), ...castRow(i), extrasRow(i), likeRow(i)) }
  let seasons = new Map<number | null, ReturnType<typeof allEpisodes>>(), on: number | null = null, others: Item[] = []
  const name = (n: number | null) => n === 0 ? "Specials" : `Season ${n ?? "?"}`
  const list = el("ol", {className: "eps"}), tabs = el("div", {className: "tabs"}), whole = el("button"), {row, dress} = titleTools(i)
  // The one after the last they saw, or that one itself if they stopped in it.
  const play = el("button", {type: "button", className: "main"}), dressPlay = () => {
    const all = [...seasons].filter(([n]) => n !== 0).flatMap(([, e]) => e), last = all.findLastIndex(e => e.seen || e.percent), e = (all[last]?.seen ? all[last + 1] : all[last]) ?? all[0]
    play.hidden = !e; if (!e) return
    play.replaceChildren(icon("play"), `${e.percent && !e.seen ? "Resume" : "Play"} S${e.season ?? "?"}, E${e.episode ?? "?"}`)
    play.onclick = () => getItem(e.server, e.id).then(x => openPlayer(titleOf(x), {server: x.server, id: x.id, ...usualTracks(x)}, early(x.resume), x)).catch(playerFail)
  }
  const open = (n: number | null) => {
    on = n
    for (const b of tabs.children) b.ariaPressed = String((b as HTMLElement).dataset.n === String(n))
    list.replaceChildren(...(seasons.get(n) ?? []).map(e => {
      const as: Card = {...i, server: e.server, id: e.id, kind: "episode", code: e.season == null || e.episode == null ? "" : `S${e.season} E${e.episode}`, sub: e.title, seen: e.seen, percent: e.percent ?? 0, also: undefined}, still = (c: Card) => { e.seen = c.seen; e.percent = c.percent; dressSeason(); return art(c, "still", e.id) }
      return el("li", {className: e.seen || e.percent ? "" : "new"}, withMenu(el("a", {href: itemLink(e)}, still(as), el("span", {}, el("small", {}, e.episode == null ? "" : `Episode ${e.episode}`), el("b", {}, e.title))), as, still))
    }))
    dressSeason()
  }
  // A season is watched on every server that has it.
  const dressSeason = () => {
    dressPlay()
    const n = on, all = seasons.get(n) ?? [], seen = all.length > 0 && all.every(e => e.seen), parts = [i, ...others].flatMap(o => [...new Set(o.episodes.filter(e => e.season === n && e.seasonId).map(e => e.seasonId!))].map(id => ({server: o.server, id, serverName: o.serverName})))
    whole.replaceChildren(icon(seen ? "unseen" : "check"), `Mark ${n === 0 ? "specials" : "season"} as ${seen ? "unwatched" : "watched"}`); whole.hidden = !parts.length
    whole.onclick = async () => {
      whole.disabled = true
      if (await marked({...i, ...parts[0], also: parts.slice(1)}, seen ? "unwatched" : "watched")) { for (const e of all) { e.seen = !seen; e.percent = 0 }; if (on === n) open(n) }
      whole.disabled = false
    }
  }
  onMarked = (id, seen) => { if (id !== i.id) return; i.seen = seen; dress(); for (const e of [...seasons.values()].flat()) { e.seen = seen; e.percent = 0 }; open(on) }
  const fill = (episodes: ReturnType<typeof allEpisodes>) => {
    seasons = new Map(); for (const e of episodes) seasons.set(e.season, [...seasons.get(e.season) ?? [], e])
    tabs.replaceChildren(...[...seasons.keys()].map(n => { const b = el("button", {onclick: () => open(n)}, name(n)); b.dataset.n = String(n); return b }))
  }
  fill(allEpisodes(i, [])); open(season && seasons.has(+season) ? +season : [...seasons.keys()].find(n => n !== 0) ?? 0)
  copiesOf(i).then(found => { others = found; dressSeason(); const all = allEpisodes(i, others); if (all.length > i.episodes.length) { fill(all); open(seasons.has(on) ? on : [...seasons.keys()].find(n => n !== 0) ?? 0) } })
  return () => { here(); show(hero(i, el("div", {className: "acts"}, play), row), tabs, el("div", {className: "acts"}, whole, ...keepSeason(i.title, () => seasons.get(on) ?? [])), list, ...castRow(i), extrasRow(i), likeRow(i)) }
}
const pages: Record<string, (...args: string[]) => Page | Promise<Page>> = {
  async ""() {
    me = (await api<{user: User} | null>("/api/auth/get-session"))?.user
    let old: Kept | null = null
    try { old = JSON.parse(store.get("home")!) } catch {}
    if (me) await Promise.race([knowPictures(), new Promise(ok => setTimeout(ok, 400))])
    if (!me || !old || old.user !== me.id || !old.page.rows.length) return homePage(await freshHome())
    home ??= old.page; drawSide()
    const mine = visit, was = JSON.stringify(old)
    // The new page takes over only while nobody has started using this one. Otherwise it waits for the next visit.
    const began = performance.now()
    freshHome().then(async now => {
      if (!now.page.rows.length && now.page.errors.length && now.page.errors.every(e => !e.expired && !e.at)) { if (mine === visit) toast("Can't reach your servers. This may be out of date"); return }
      const paint = JSON.stringify(now) !== was && await homePage(now)
      if (paint && mine === visit && usedAt < began && $("player").hidden) gently(paint)
    }).catch(e => { if (mine === visit) e instanceof Failure && e.status === 401 ? login() : toast("Can't reach Mizly. This may be out of date") })
    return homePage(old)
  },
  async lib(server, id) {
    await wantHome()
    const lib = home!.libraries.find(l => l.server === server && l.id === id) ?? myLibraries()[0]
    if (!lib) mustReach()
    if (!lib) return () => show(el("div", {className: "empty"}, el("h1", {}, "No libraries yet"), el("a", {href: "#/connect", className: "main"}, icon("plus"), "Add a server")))
    const groups = sameName(myLibraries()), mine = groups.find(g => g.includes(lib)) ?? [lib]   // a hidden one still opens by its link
    const all = longGrid(), more = el("button", {}, "Show more"), none = el("p", {role: "status", hidden: true}, "No matches. Try another genre, or include watched titles."), key = lib.kind + " " + libraryName(lib), look: Look = looks.get(key) ?? {sort: "", genre: "", unseen: false}
    let books = readLibraries(mine, look)
    const load = async (fresh?: boolean) => {
      const now = books
      more.disabled = true
      const d = await now.read().finally(() => { if (now === books) more.disabled = false })
      if (now !== books) return   // they chose something else meanwhile
      if (fresh) { all.clear(); all.whole.classList.remove("old") }
      for (const n of d.changed) all.put(n, card(books.out[n]))   // a title moves to a better server once that one is read
      more.hidden = !d.more; none.hidden = !!books.out.length || !look.genre && !look.unseen
    }
    more.onclick = () => load().catch(fail)
    // More come by themselves before someone gets there. Watching again each time also goes on when a page of titles doesn't fill the screen.
    const ahead = new IntersectionObserver(([e]) => { if (e.isIntersecting && !more.disabled && !more.hidden) load().then(() => { ahead.unobserve(more); if (more.isConnected) ahead.observe(more) }, () => {}) }, {rootMargin: "1500px"})
    ahead.observe(more)
    const [genres] = await Promise.all([genresOf(mine), load()])
    // The letters down the side start the list again from there. An older app knows neither those nor how many titles there are.
    const count = el("span", {className: "many"}), letters = el("nav", {className: "letters", ariaLabel: "Letters", hidden: true}, ..."#ABCDEFGHIJKLMNOPQRSTUVWXYZ".split("").map(l => el("button", {type: "button", onclick: () => { look.from = l === "#" ? "" : l; again(); scrollTo(0, 0) }}, l)))
    const tally = async () => {
      const all = await Promise.all(mine.map(l => soon<{count: number}>("/api/count?" + new URLSearchParams({server: l.server, id: l.id, kind: l.kind, ...(look.genre && {genre: look.genre}), ...(look.unseen && {unseen: ""})})).then(d => d.count, () => 0)))
      count.textContent = mine.length === 1 && all[0] ? `${all[0].toLocaleString()} ${all[0] === 1 ? "title" : "titles"}` : ""; letters.hidden = !!look.sort || !all.some(Boolean); main.classList.toggle("lettered", !letters.hidden)
      for (const b of letters.children) b.toggleAttribute("aria-current", b.textContent === (look.from || "#"))
    }
    const again = () => { looks.set(key, look); books = readLibraries(mine, look); all.whole.classList.add("old"); none.hidden = more.hidden = true; load(true).catch(fail); void tally() }   // the ones from before stay until the new ones are there
    void tally()
    const picker = (label: string, now: string, choices: [string, string][], chose: (value: string) => void) => el("select", {className: "set", ariaLabel: label, onchange: e => { chose(e.target.value); again() }}, ...choices.map(([value, text]) => el("option", {value, selected: value === now}, text)))
    const tools = genres ? [el("div", {className: "look"}, picker("Sort by", look.sort, [["", "Title (A–Z)"], ["added", "Recently added"], ["released", "Newest first"], ["rating", "Highest rated"]], v => { look.sort = v as Look["sort"] }),
      ...(genres.length ? [picker("Genre", look.genre, [["", "All genres"], ...genres.map((g): [string, string] => [g, g])], v => { look.genre = v })] : []),
      el("label", {}, el("input", {type: "checkbox", role: "switch", checked: look.unseen, onchange: e => { look.unseen = e.target.checked; again() }}), "Unwatched only"),
      el("button", {type: "button", onclick: () => lucky(mine).then(one => { one ? location.hash = itemLink(one) : toast("You've watched everything in your libraries.") }).catch(fail)}, icon("dice"), "Shuffle"), count)] : []
    const tabs = el("nav", {className: "tabs", ariaLabel: "Libraries"}, ...groups.map(g => {
      const a = el("a", {href: libraryLink(g[0]), className: groups.length < 4 ? "not-top" : ""}, icon(g[0].kind), g[0].title)
      if (g === mine) a.setAttribute("aria-current", "page")
      return a
    }))
    setTabs(tabs)
    const size: HTMLInputElement = el("input", {type: "range", min: 90, max: 240, value: posterSize(), ariaLabel: "Poster size", oninput: () => setPref(sized("poster"), +size.value)})
    return () => { show(el("div", {className: "head" + (groups.length < 4 ? " named-on-top" : "")}, el("h1", {}, mine[0].title), size), el("div", {className: "strips"}, tabs, ...tools), all.whole, letters, none, el("div", {className: "acts"}, more)); tabs.querySelector("[aria-current]")?.scrollIntoView({block: "nearest", inline: "center"}) }
  },
  search(q = "") {
    const recent = () => {
      const all = searched(), go = (q: string) => el("button", {type: "button", translate: false, onclick: () => { box.value = q; void look() }}, icon("search"), q)
      return all.length ? [el("div", {className: "tabs recent", ariaLabel: "Recent searches"}, ...all.map(go), el("button", {type: "button", onclick: () => { store.set(mySearches(), ""); void look() }}, "Clear"))] : []
    }
    const box = el("input", {type: "search", value: q, placeholder: "Movies and shows", ariaLabel: "Search all servers", enterKeyHint: "search"}), found = el("div", {role: "status"})
    let last: AbortController | undefined, wait: number | undefined
    const look = async () => {
      if (location.hash.split("/")[1] !== "search") return   // they went on meanwhile, and the address is the next page's
      const q = box.value.trim(), mine = new AbortController()
      last?.abort(); last = mine
      rename("#/search" + (q && "/" + encodeURIComponent(q)))   // so Back returns to these results
      if (!q) { const before = recent(); found.replaceChildren(...before); const popular = await wishesFor("", mine.signal); if (!mine.signal.aborted) found.replaceChildren(...before, ...popular); return }
      try {
        let have: Card[] = []
        const servers = searchAll(q, mine.signal, (items, errors, done) => { have = items; found.replaceChildren(...troubles(errors), ...(items.length ? [grid(items, true)] : done && errors.length ? [] : [el("p", {}, done ? `Nothing found for “${q}”. Check the spelling, or try fewer words.` : "Searching…")])) })
        const more = wishesFor(q, mine.signal, servers.then(() => have, () => have)), person = q.includes(" ") ? lead("person", {name: q}).then(d => oneEach(d.items.filter(isOn)), () => []) : Promise.resolve([])   // a whole name can be somebody's
        await servers
        const withThem = await person
        if (!mine.signal.aborted && withThem.length) { if (!have.length) found.querySelector(":scope > p:not([class])")?.remove(); found.append(el("h2", {}, `With ${q}`), grid(withThem)); have = [...have, ...withThem] }
        const wanted = await more
        if (mine.signal.aborted || !wanted.length) return
        if (!have.length) found.querySelector(":scope > p:not([class])")?.remove()   // "Nothing found"
        found.append(...wanted)
      } catch (e) { if (!mine.signal.aborted) e instanceof Failure && e.status === 401 ? login() : found.replaceChildren(el("p", {className: "bad"}, reason(e))) }
    }
    box.oninput = () => { clearTimeout(wait); wait = setTimeout(look, 300) }
    return () => { show(el("h1", {}, "Search"), el("form", {className: "find", role: "search", ariaLabel: "Search", onsubmit: e => { e.preventDefault(); box.blur(); look() }}, icon("search"), box), found); look(); if (!q) box.focus() }
  },
  async activity() {
    const d = await api<{items: Watching[], errors: Problem[]}>("/api/activity")
    return () => show(bar("Playing on your servers", "#/admin"), ...problems(d.errors), d.items.length ? el("div", {className: "watching"}, ...d.items.map(p => el("article", {}, art(p, "card"),
      el("div", {}, el("b", {}, p.title), facts(p.code, p.sub), el("p", {className: "who"}, avatar(p.user || "?"), [p.user, p.paused ? "paused" : "watching"].filter(Boolean).join(" "), el("small", {}, [p.device, p.serverName].filter(Boolean).join(", "))))))) : el("p", {}, "Nobody is watching right now."))
  },
  // What the poster already told shows at once, and the rest comes when the server has answered.
  async item(server, id, season) {
    const c = clicked; if (c?.server === server && c.id === id) getReady(c)
    const real = titlePage(server, id, season, c?.id === id ? c.kind : undefined)
    clicked = null; real.catch(() => {})
    const soon = c?.server === server && c.id === id ? await Promise.race([real, new Promise<null>(ok => setTimeout(ok, 600, null))]) : await real
    if (soon || !c) return soon ?? undefined
    const mine = visit, i = {...c, overview: "", resume: 0, length: 0, rated: "", episodes: [], audio: [], subs: [], year: 0, chapters: [], marks: []} as Item
    return () => {
      show(hero(i, el("div", {className: "acts"}, el("button", {type: "button", className: "main", disabled: true}, icon("play"), "Loading"))))
      real.then(draw => { if (mine === visit) gently(draw) }, e => { if (mine === visit) fail(e) })
    }
  },
  // Where there's place, the sections stay at the side and the chosen one opens next to them.
  async settings(name) {
    if (me?.kids) return kidsPage()
    if (!sides.matches) return (SETTINGS[name] ?? SETTINGS.menu)()
    const [draw, lines] = await Promise.all([(name === "account" && alone() ? SETTINGS.general : SETTINGS[name] ?? SETTINGS.general)(), sections()])
    return draw && (() => {
      const old = main.querySelector(".sections"), from = old?.scrollTop ?? 0, held = old?.contains(document.activeElement)
      draw()
      const up = main.querySelector<HTMLAnchorElement>(".titlebar a")?.hash, here = [location.hash, up, "#/settings/general"]
      const side = el("nav", {className: "sections", ariaLabel: "Settings"}, el("h1", {}, "Settings"), ...lines), all = [...side.querySelectorAll("a")], now = here.map(h => all.find(a => a.hash === h)).find(a => a)
      main.classList.add("sided"); main.replaceChildren(side, el("div", {className: "section"}, ...main.childNodes))
      now?.setAttribute("aria-current", "page"); side.scrollTop = from; if (held) now?.focus({preventScroll: true})
    })
  },
  connect(kind, key) {
    if (kind === "plex") return key ? pickPlex(key) : startPlex()
    if (kind in KINDS) return () => connectForm(kind as ServerType, key)
    return () => show(bar("Add a server", "#/settings/servers"), group(...(Object.entries(KINDS) as [ServerType, [string, string]][]).map(([k, [name, sub]]) => line({lead: badge(k), title: k === "plex" ? "Sign in with Plex" : `Connect to ${name}`, sub, href: "#/connect/" + k}))), nearby())
  },
  join() {
    welcome("Welcome to Mizly", "Make an account, then connect your own Plex, Jellyfin, Emby or Silo.", (error, back) => {
      const [name, email, password] = accountFields()
      gate("Create your account", [el("p", {}, "Then connect your own Plex, Jellyfin, Emby or Silo."), name, email, password, el("button", {className: "main"}, "Create account"), ...back], () => signUp(name, email, password)).textContent = error
    })
  },
  async invite(token) {
    try { await api("/api/auth/invite", {token}) }
    catch (e) { frame(false); return show(el("div", {className: "gate"}, el("h1", {}, reason(e)), el("p", {}, "Ask for a new link, or sign in if you already have an account."), el("a", {href: "#/", className: "main"}, "Sign in"))) }
    welcome("Join Mizly", "You're invited. Choose how to sign in from now on.", (error, back) => {
      const [name, email, password] = accountFields()
      gate("Join Mizly", [name, email, password, el("button", {className: "main"}, "Create account"), ...back], () => signUp(name, email, password)).textContent = error
    })
  },
  forgot() {
    const email = field("Email", {type: "email", autocomplete: "email"})
    gate("Reset your password", [email, el("button", {className: "main"}, "Send reset link"), el("a", {href: "#/", className: "quiet"}, "Back to sign in")], async () => {
      await api("/api/auth/request-password-reset", {email: email.input.value})
      show(el("div", {className: "gate"}, el("h1", {}, "Check your email"), el("p", {}, "If that address has an account, a reset link is on its way. Nothing arrived? Ask the owner of this Mizly to make you a reset link."), el("a", {href: "#/", className: "main"}, "Back to sign in")))
    })
  },
  reset(token) {
    const password = field("New password", {type: "password", autocomplete: "new-password", minLength: 10}, "At least 10 characters")
    gate("Choose a new password", [password, el("button", {className: "main"}, "Save password")], async () => {
      await api("/api/auth/reset-password", {token, newPassword: password.input.value})
      location.hash = "#/"
    })
  },
  party: code => partyPage(code),
  room(id) {
    try { sessionStorage.removeItem("invited") } catch {}
    if (hosting?.room === id) return void joinRoom(id, hosting.name ?? "Host")
    // A tap is needed anyway: browsers refuse to start video with sound without one.
    const name = field("Your name", {maxLength: 30, value: store.get("name") ?? me?.name ?? "", autocomplete: "nickname"})
    gate("Watch together", [name, el("button", {className: "main"}, "Join the room"),
      ...(!APP && /Android/.test(navigator.userAgent) ? [el("a", {className: "quiet", href: "mizly:" + location.href}, "Open in the Mizly app")] : [])], async () => { store.set("name", name.input.value); joinRoom(id, name.input.value) })
  },
}

// ---------- signing in
const PUBLIC = ["join", "invite", "forgot", "reset"]
const logo = () => el("img", {src: "/icon.svg", alt: "", className: "logo"})
// A page with one form on it, for people who aren't signed in.
function gate(title: string, kids: Kid[], submit: () => unknown, note = el("p", {className: "bad", role: "alert"})) {
  frame(false)
  const f = el("form", {className: "gate"}, logo(), el("h1", {}, title), ...kids, note)
  f.onsubmit = async e => {
    e.preventDefault(); const button = e.submitter as HTMLButtonElement; note.textContent = ""; button.disabled = true
    try { await submit() } catch (err) { note.textContent = reason(err) }
    button.disabled = false
  }
  show(f)
  return note
}
async function toGoogle(path: string, callbackURL: string) {
  location.href = (await api<{url: string}>(path, {provider: "google", callbackURL, errorCallbackURL: "/", disableRedirect: true})).url
}
// The first thing people see: one big button for each way in. With only email set up, that is just the form.
async function welcome(title: string, lead: string, form: (error: string, back: Kid[]) => unknown, error = ""): Promise<void> {
  frame(false)
  const can = await api<SignIns>("/api/auth/options").catch((): SignIns => ({}))
  if (can.setup) return setup(can.setup)
  const other = location.hash === "#/join" ? [el("a", {href: "#/", className: "quiet"}, "Already have an account? Sign in")] : can.open && !location.hash.startsWith("#/invite/") ? [el("a", {href: "#/join", className: "quiet"}, "New here? Create an account")] : []
  // Google refuses to show its sign-in inside other apps.
  if (!can.google || APP || DESKTOP) return void form(error, can.google ? [el("p", {}, "Google sign-in only works in a browser. To use a password here, set one with “Forgot your password?”."), ...other] : other)
  const note = el("p", {className: "bad", role: "alert"}, error), again = () => welcome(title, lead, form)
  show(el("div", {className: "gate"}, logo(), el("h1", {}, title), el("p", {}, lead),
    el("button", {className: "main", onclick: () => toGoogle("/api/auth/sign-in/social", "/").catch(e => { note.textContent = reason(e) })}, "Continue with Google"),
    el("button", {onclick: () => form("", [el("button", {type: "button", onclick: again}, "Other ways to sign in"), ...other])}, icon("mail"), "Continue with email"), ...other, note))
}
// Google sends people back with ?error=… when signing in didn't work.
function socialError() {
  const code = new URLSearchParams(location.search).get("error")
  if (!code) return ""
  history.replaceState(null, "", "/" + location.hash)
  if (code === "account_not_linked") return "That email already has an account. Sign in with your password, then connect it under Settings."
  return code === "access_denied" ? "Sign-in was cancelled." : "That didn't work. If you're new here and have an invite link, open it first, then try again."
}
async function setup(state: string) {
  if (state === "closed") return show(el("div", {className: "gate"}, logo(), el("h1", {}, "Restart to set up"), el("p", {}, "For safety, a new Mizly can only be claimed in its first hour. Restart it, then open this page again.")))
  const [name, email, password] = accountFields()
  gate("Set up Mizly", [el("p", {}, "This account will own this Mizly. You'll add your servers next."), name, email, password, el("button", {className: "main"}, "Create owner account")], async () => {
    await api("/api/auth/setup", {address: location.origin})
    await signUp(name, email, password)
  })
}
const accountFields = () => [field("Username", {autocomplete: "username", minLength: 3, maxLength: 30, pattern: "[A-Za-z0-9_.]+", title: "Letters, numbers, dots and underscores"}),
  field("Email", {type: "email", autocomplete: "email"}), field("Password", {type: "password", autocomplete: "new-password", minLength: 10}, "At least 10 characters")]
async function signUp(name: Field, email: Field, password: Field) {
  const username = name.input.value
  await api("/api/auth/sign-up/email", {name: username, username, email: email.input.value, password: password.input.value})
  location.hash === "#/" || !location.hash ? route() : location.hash = "#/"
}
function login() {
  void chooseProfile().then(asks => { if (!asks) signIn() }, signIn)   // inside an app nobody signs in, but several people may use it
}
function signIn() {
  if (location.hash.startsWith("#/room/")) try { sessionStorage.setItem("invited", location.hash) } catch {}   // making an account or signing in with Google leaves this page
  return welcome("Mizly", "Sign in to start watching.", (error, back) => {
    const who = field("Username or email", {autocomplete: "username", autocapitalize: "none"}), password = field("Password", {type: "password", autocomplete: "current-password"})
    gate("Sign in", [who, password, el("button", {className: "main"}, "Sign in"), ...back, el("a", {href: "#/forgot", className: "quiet"}, "Forgot your password?")], async () => {
      const id = who.input.value.trim(), kind = id.includes("@") ? "email" : "username"
      await api("/api/auth/sign-in/" + kind, {[kind]: id, password: password.input.value})
      route()
    }).textContent = error
  }, socialError())
}

// ---------- people, for the owner
const refresh = (box?: HTMLDialogElement) => { box?.close(); return route() }
const inviteLine = (i: Invited) => line({lead: avatar(i.note), title: i.note, sub: "Invited, not joined yet", onclick: () => {
  const box = sheet(i.note, el("p", {}, "The link was only shown once. If it got lost, cancel this and make a new one."), sureButton("Cancel invite", "Tap again to cancel it", () => api("/api/people", {cancel: i.id}).then(() => refresh(box))))
}})
const ROLES: Record<string, string> = {owner: "Owner", admin: "Admin"}
const ago = (when?: string | null) => { if (!when) return ""; const d = Math.floor((Date.now() - +new Date(when)) / 864e5); return d < 1 ? "today" : d < 2 ? "yesterday" : d < 60 ? `${d} days ago` : new Date(when).toLocaleDateString() }
const personLine = (p: User) => {
  const change = p.role !== "owner" && (me!.role === "owner" || p.role === "member")
  return line({lead: avatar(p.name), title: p.name, sub: [ROLES[p.role] ?? "", p.email, uses(p) || "no server yet"].filter(Boolean).join(", "), onclick: change ? () => {
    const reset: HTMLButtonElement = el("button", {type: "button", onclick: async () => { const d = await api<{reset: string}>("/api/people", {reset: p.id}); reset.replaceWith(...linkBox(`Send this to ${p.name}. It lets them choose a new password, for 1 hour.`, d.reset)) }}, "Make a password reset link")
    const box = sheet(p.name, el("p", {}, p.email), el("p", {}, [`Joined ${ago(p.joined)}`, p.seen && `last here ${ago(p.seen)}`, plural(p.servers ?? 0, "server", "servers") + " connected"].filter(Boolean).join(", ")),
      ...(me!.role === "owner" ? [group(option("Admin", "Can see how busy Mizly is, invite, and look after members", el("input", {type: "checkbox", role: "switch", checked: p.role === "admin", onchange: e => { const on = e.target.checked; api("/api/people", {id: p.id, admin: on}).then(() => { p.role = on ? "admin" : "member" }).catch(fail) }})))] : []),
      reset, sureButton(`Remove ${p.name}`, "Tap again to remove them", () => api("/api/people", {remove: p.id}).then(() => refresh(box))))
    box.addEventListener("close", () => route())
  } : null})
}
function inviteSheet() {
  const name = field("Who is it for?", {maxLength: 60})
  const f: HTMLFormElement = form([name], "Create link", async () => { const d = await api<{link: string}>("/api/people", {invite: name.input.value}); f.replaceWith(...linkBox("Send them this link. It works once, for 7 days.", d.link)); box.addEventListener("close", () => route()) })
  const box = sheet("Invite someone", f)
}

// ---------- media servers
const KINDS: Record<ServerType, [string, string]> = {plex: ["Plex", "With a short code, on any device"], jellyfin: ["Jellyfin", "With your Jellyfin username and password"],
  emby: ["Emby", "With your Emby username and password"], silo: ["Silo", "With your Silo username and password"]}
const watchable = (c: Server) => c.type in KINDS   // Seerr is kept with them, but has nothing to watch
function serverLine(c: Server, everyone?: User[]) {
  const [kind] = KINDS[c.type], shared = c.shared.includes("*") ? "shared with everyone" : c.shared.length ? `shared with ${c.shared.length}` : ""
  const about = c.mine ? [kind, shared].filter(Boolean).join(", ") : `${kind}, shared with you`, on = isOn({server: c.id})
  const row = line({lead: badge(c.type), title: c.name, sub: on ? about : "Turned off", onclick: c.mine ? () => serverSheet(c, everyone) : null})
  const flip = el("input", {type: "checkbox", role: "switch", checked: on, ariaLabel: `Use ${c.name}`, onchange: () => {
    setPref("off", [...(prefs.off ?? []).filter(id => id !== c.id), ...(flip.checked ? [] : [c.id])]); forgetHome()
    row.querySelector("small")!.textContent = flip.checked ? about : "Turned off"
  }})
  return el("div", {className: "switched"}, row, flip)
}
function serverSheet(c: Server, everyone?: User[]) {
  const note = el("p", {className: "bad", role: "alert"}), toggles = el("div", {className: "group"})
  const others = (everyone ?? []).filter(p => p.role !== "owner")
  const draw = () => {
    const all = c.shared.includes("*")
    const toggle = (id: string, title: string, sub: string, off = false) => el("label", {}, el("span", {}, el("b", {}, title), ...(sub ? [el("small", {}, sub)] : [])),
      el("input", {type: "checkbox", role: "switch", value: id, checked: off || c.shared.includes(id), disabled: off}))
    toggles.replaceChildren(...(c.open ? [] : [toggle("*", "Everyone I invite", "Now and later")]), ...others.map(p => toggle(p.id, p.name, "", all)))
  }
  toggles.onchange = async e => {
    const on = e.target as HTMLInputElement, people = on.value === "*" ? (on.checked ? ["*"] : []) : [...toggles.querySelectorAll<HTMLInputElement>("input:checked")].map(b => b.value)
    try { c.shared = (await api<{connections: Server[]}>("/api/connections", {share: c.id, with: people})).connections.find(x => x.id === c.id)!.shared } catch (err) { note.textContent = reason(err) }
    draw()
  }
  draw()
  const box = sheet(c.name, el("p", {}, [KINDS[c.type][0], c.account && `signed in as ${c.account}`].filter(Boolean).join(", ")), c.url.endsWith(".home.mizly") ? el("p", {className: "dim"}, "Only works while a Mizly app for Windows or Android is open in the same home") : "", ...(everyone ? [el("h3", {}, "Who else can use it"), toggles] : []), note,
    sureButton("Disconnect", "Tap again to disconnect", () => api("/api/connections", {remove: c.id}).then(() => { forgetHome(); refresh(box) })))
  box.addEventListener("close", () => route())
}
/** Servers on the same network, for the apps: a browser can't look for them. Stays empty when there are none. */
function nearby(kind?: ServerType) {
  const box = el("div", {role: "status"})
  if (OWN?.near) {
    box.append(el("p", {className: "dim"}, "Looking on your network…"))
    OWN.near().then(async found => {
      const [{near}, {connections}] = await Promise.all([api<{near: (Near & {name: string})[]}>("/api/connect/near", {found}), api<{connections: Server[]}>("/api/connections")])
      const fresh = near.filter(n => (!kind || n.type === kind) && !connections.some(c => c.mine && (c.url === n.address || !!n.id && c.url.endsWith(`.${n.id}.home.mizly`))))
      box.replaceChildren(...(fresh.length ? [el("div", {className: "head"}, el("h2", {}, "On your network")), group(...fresh.map(n => line({lead: badge(n.type), title: n.name, sub: KINDS[n.type][0], onclick: () => meet(n)})))] : []))
    }).catch(() => box.replaceChildren())
  }
  return box
}
async function enter(type: ServerType, address: string, username: string, password: string) {
  const there = await HOME?.who(address).catch(() => null)   // Mizly itself may be somewhere else
  await api("/api/connect", {type, address, home: there?.id, username, password})
  arrive()
}
/** A server that was found at home. It says who watches there, so most people only type a password. */
async function meet(n: Near & {name: string}) {
  const {people} = await api<{people: {name: string, open: boolean}[]}>("/api/connect/people", {address: n.address}).catch(() => ({people: []}))
  const page = (...kids: Kid[]) => show(bar(n.name, "#/connect"), el("div", {className: "meet"}, ...kids))
  const code = n.type === "jellyfin" ? [el("button", {type: "button", onclick: () => quickConnect(n.address).catch(e => toast(reason(e)))}, icon("keys"), "Use a code instead")] : []
  const everyone = () => page(el("h2", {}, "Who's watching?"), el("div", {className: "faces"},
    ...people.map(p => el("button", {type: "button", onclick: () => p.open ? enter(n.type, n.address, p.name, "").catch(() => ask(p.name)) : ask(p.name)}, avatar(p.name), el("b", {translate: false}, p.name))),
    el("button", {type: "button", onclick: () => ask()}, el("i", {className: "badge plain"}, icon("plus")), el("b", {}, "Someone else"))), ...code)
  const ask = (name = "") => {
    const who = field("Username", {autocapitalize: "none", autocomplete: "off"}), password = field("Password", {type: "password", autocomplete: "off", required: false}, "Only used to sign in. Mizly doesn't store it.")
    page(name ? avatar(name) : badge(n.type), el("h2", {translate: !name}, name || "Who are you?"), form([...(name ? [] : [who]), password], "Sign in", () => enter(n.type, n.address, name || who.input.value, password.input.value)),
      ...(people.length ? [el("button", {type: "button", onclick: everyone}, "Back to all users")] : code));
    (name ? password : who).input.focus()
  }
  people.length ? everyone() : ask()
}
function connectForm(kind: ServerType, at = "") {
  const address = field("Server address", {value: at, placeholder: "192.168.1.20:8096", autocapitalize: "none", inputMode: "url"}, kind === "silo" ? "The port Silo uses for Jellyfin apps, 8096 unless you changed it" : HOME ? `The address you use at home works too${OWN ? "" : ". If your browser asks to look on your network, choose Allow"}` : "The address you use in a browser")
  const who = field("Username", {autocapitalize: "none", autocomplete: "off"}), password = field("Password", {type: "password", autocomplete: "off", required: false}, "Only used to sign in. Mizly doesn't store it.")
  show(bar(`Connect to ${KINDS[kind][0]}`, "#/connect"), form([address, who, password], "Connect", () => enter(kind, address.input.value, who.input.value, password.input.value)), ...(kind === "jellyfin" ? [quick()] : []), ...(at ? [] : [nearby(kind)]))
  function quick() {
    const note = el("p", {role: "status"}), button = el("button", {type: "button", onclick: async () => {
      if (!address.input.value.trim()) { note.className = "bad"; note.textContent = "Enter the server address first"; return address.input.focus() }
      button.disabled = true; note.className = ""; note.textContent = "Checking…"
      try { await quickConnect(address.input.value) } catch (e) { note.className = "bad"; note.textContent = reason(e); button.disabled = false }
    }}, icon("keys"), "Use a code instead")
    return el("div", {className: "form"}, button, el("small", {}, "No password needed: approve a short code in Jellyfin on your phone or computer."), note)
  }
  if (at) who.input.focus()
}
/** Whether a link opens outside the app. Older apps would show it over this page. */
const OPENS = !APP || !TV && / MizlyApp\/\S+\+out/.test(navigator.userAgent)
/** Signs in with Plex, to add its servers or for one of Mizly's own pages, which finds what it left and the key under "plex-for". */
async function startPlex(want?: {page: string, address?: string}, letters = TV) {
  // Where there's a browser, Plex's own sign-in page opens at once, and a long code is already in its address. A TV has none, so there it's a square to scan, and four letters to type at plex.tv/link.
  // Plex shows people who asked for a sign-in and from where, so this browser asks. If it can't, Mizly does, for the letters only.
  const ask = async (strong: boolean) => {
    const mine = await fetch("https://plex.tv/api/v2/pins" + (strong ? "?strong=true" : ""), {method: "POST", headers: {Accept: "application/json", "X-Plex-Product": "Mizly", "X-Plex-Client-Identifier": "mizly-" + me!.id}, credentials: "omit", signal: AbortSignal.timeout(5000)})
      .then(r => r.ok ? r.json() as Promise<{id: number, code: string}> : null).catch(() => null)
    return mine || !strong ? api<{key: string, client: string, code: string}>("/api/connect/plex", mine ? {id: mine.id, code: mine.code} : {}) : null
  }
  const opens = OPENS, browser = !APP && !DESKTOP   // older apps would show Plex's page over this one
  const page = await ask(true), typed = letters || !page || !opens ? await ask(false) : null, keys = [page, typed].flatMap(p => p ? [p.key] : [])
  // A browser comes back by itself. From an app Plex opens elsewhere, and this page stays.
  const signIn = page ? "https://app.plex.tv/auth#?" + new URLSearchParams({clientID: page.client, code: page.code, "context[device][product]": "Mizly", ...(browser && !typed && {forwardUrl: `${location.origin}/?plex=${page.key}`})}) : "https://plex.tv/link"
  want ? sessionStorage.setItem("plex-for", JSON.stringify(want)) : sessionStorage.removeItem("plex-for")
  if (want) history.pushState(null, "", "/#/connect/plex")   // so Back leads to the page that asked
  const says = el("p", {role: "status", className: "waits"}, "Mizly continues automatically once you approve"), back = bar("Connect to Plex", "#/" + (want?.page ?? "connect")), again = () => void startPlex(want, true).catch(x => toast(reason(x)))
  const letters_ = typed && el("p", {className: "code", translate: false, ariaLabel: [...typed.code].join(" ")}, typed.code.toUpperCase())
  if (TV) document.body.dataset.page = "connect"   // also when it comes from the first screen
  if (typed && !opens) show(back, el("div", {className: "lobby typed scan"}, el("div", {}, el("p", {}, "Type these letters at plex.tv/link"), letters_!, says), el("figure", {}, qrCode(signIn), el("figcaption", {}, "Or scan this with your phone"))))
  else if (typed) show(back, el("div", {className: "lobby typed"}, el("p", {}, "Type these letters at plex.tv/link"), letters_!, el("a", {href: "https://plex.tv/link", target: "_blank", rel: "noopener", className: "main"}, icon("link"), "Open plex.tv/link"),
    ...(page ? [el("a", {href: signIn, target: "_blank", rel: "noopener", className: "plain"}, "Sign in with Plex")] : []), says))
  else {
    show(back, el("div", {className: "lobby typed"}, el("h2", {}, "Sign in on Plex's page"), el("p", {}, "It opens in your browser. Approve Mizly there, then come back."),
      el("a", {href: signIn, className: "main"}, icon("link"), "Open Plex again"), el("button", {type: "button", className: "plain", onclick: again}, icon("keys"), "Use a code instead"), says))
    if (sessionStorage.getItem("plex-went")) sessionStorage.removeItem("plex-went")   // they came back without signing in, so they stay here
    else { if (browser) sessionStorage.setItem("plex-went", "1"); location.href = signIn }
  }
  const look = async () => {
    if (!says.isConnected) return
    try { for (const k of keys) if ((await api<{approved: boolean}>("/api/connect/plex/" + encodeURIComponent(k))).approved) return says.isConnected ? void (location.href = `${location.origin}/?plex=${k}`) : undefined }
    catch (e) { if (!hiccup(e)) return says.replaceWith(el("p", {className: "bad", role: "alert"}, reason(e)), el("button", {type: "button", className: "main", onclick: () => startPlex(want).catch(x => toast(reason(x)))}, "Try again")) }
    setTimeout(look, 2000)
  }
  setTimeout(look, 2000)
}
async function pickPlex(key: string) {
  type Found = {id: string, name: string, owned: boolean}
  let d: {approved: boolean, servers: Found[]} = {approved: false, servers: []}
  for (let tries = 0; tries < 5; tries++) {   // Plex can take a moment to pass the approval on
    d = await api("/api/connect/plex/" + encodeURIComponent(key))
    if (d.approved) break
    await new Promise(r => setTimeout(r, 1000))
  }
  const sorry = (title: string, text: string) => () => show(el("div", {className: "empty"}, el("h1", {}, title), el("p", {}, text), el("a", {href: "#/connect/plex", className: "main"}, "Try again")))
  if (!d.approved) return sorry("Plex didn't approve", "Sign in on Plex's site and allow Mizly.")
  if (!d.servers.length) return sorry("No Plex servers", "That Plex account has no servers of its own and none shared with it.")
  const note = el("p", {role: "status"}), several = d.servers.length > 1
  const rows = d.servers.map(s => {
    const tick = el("input", {type: "checkbox", value: s.id, checked: s.owned || !several}), row = option(s.name, s.owned ? "Your server" : "Shared with you", tick)
    row.prepend(badge("plex"))
    return {tick, row, name: s.name}
  })
  const all = el("input", {type: "checkbox"}), add = el("button", {type: "button", className: "main"}), open = () => rows.filter(r => !r.tick.disabled), chosen = () => open().filter(r => r.tick.checked)
  const count = () => {
    const n = chosen().length
    all.checked = n > 0 && n === open().length; all.indeterminate = n > 0 && !all.checked
    add.disabled = !n; add.textContent = n ? `Add ${plural(n, "server", "servers")}` : "Choose a server"
  }
  const on = el("button", {type: "button", onclick: arrive}, "Next")
  all.onchange = () => { for (const r of open()) r.tick.checked = all.checked; count() }
  for (const r of rows) r.tick.onchange = count
  add.onclick = async () => {
    const picked = chosen()
    add.disabled = true; note.className = ""; note.textContent = `Looking for ${picked.length === 1 ? picked[0].name : "your servers"}…`
    try {
      const {failed} = await api<{failed: Record<string, string>}>("/api/connect", {type: "plex", key, servers: picked.map(r => r.tick.value)})
      forgetHome()
      if (!Object.keys(failed).length) return arrive()
      for (const r of picked) { const why = failed[r.tick.value]; r.row.querySelector("small")!.textContent = why ?? "Added"; r.tick.disabled = !why }
      note.className = "bad"; note.textContent = "Some servers couldn't be added. The others are ready to watch."
      if (Object.keys(failed).length === picked.length) note.textContent = "That didn't work. Check the servers and try again."
      else if (!on.isConnected) note.after(on)
    } catch (e) { note.className = "bad"; note.textContent = reason(e) }
    count()
  }
  count()
  return () => show(bar("Choose Plex servers", "#/connect"), group(...(several ? [option("Select all", "", all)] : []), ...rows.map(r => r.row)), add, note)
}

// ---------- settings
/** Some pages, such as one with a code, open without an address of their own. Going back then has to draw the page again. */
const bar = (title: string, back: string) => el("div", {className: "titlebar"}, el("a", {href: back, className: "round", ariaLabel: "Back", onclick: () => { if (location.hash === back) void route() }}, icon("back")), el("h1", {}, title))
const pic = (name: Icon) => el("i", {className: "pic"}, icon(name))
const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`
const option = (title: string, sub: string, control: Node) => el("label", {}, el("span", {}, el("b", {}, title), ...(sub ? [el("small", {}, sub)] : [])), control)
const drop = (title: string, sub: string, ...kids: Kid[]) => el("details", {className: "drop"}, el("summary", {}, el("span", {}, el("b", {}, title), el("small", {}, sub)), icon("next")), ...kids)
/** Stretching works only where the page itself shows the film. The choice stays on this device, because a phone and a TV have different shapes. */
const shapeOption = () => option("Picture", "On this device", el("select", {className: "set", onchange: e => shapeTo(e.target.value)}, ...[["on", "Fill"], ["off", "Fit"], ...(OWN ? [] : [["stretch", "Stretch"]])].map(([value, text]) => el("option", {value, selected: (store.get("borderless") ?? "on") === value}, text))))
const number = (name: "back" | "ahead" | "rewind" | "again" | "nextIn" | "sleep", usual: number, choices: [number, string][]) => el("select", {className: "set", onchange: e => setPref(name, +e.target.value)}, ...choices.map(([value, text]) => el("option", {value, selected: (prefs[name] ?? usual) === value}, text)))
const choose = (name: "audio" | "subs" | "quality", choices: [string | number, string][]) => el("select", {className: "set", onchange: e => setPref(name, name === "quality" ? +e.target.value : e.target.value)},
  ...choices.map(([value, text]) => el("option", {value, selected: (prefs[name] ?? choices[0][0]) === value}, text)))
const onOff = (name: "color" | "featured" | "trailers" | "saver") => el("input", {type: "checkbox", role: "switch", checked: prefs[name] !== false, onchange: e => setPref(name, e.target.checked)})
const QUALITY: [number, string][] = [[0, "Original"], [8000, "High"], [4000, "Medium"], [1500, "Low"]]
const addLine = () => line({lead: el("i", {className: "badge plain"}, icon("plus")), title: "Add a server", sub: "Plex, Jellyfin, Emby or Silo", href: "#/connect"})
/** A list people put in their own order. */
function ordered(rows: () => {key: string, title: string, sub?: string, trail?: Node}[], save: (keys: string[]) => void) {
  const list = el("div", {className: "group"})
  const draw = (focus?: [number, number]) => {
    const all = rows()
    const move = (n: number, by: number) => { const keys = all.map(r => r.key); [keys[n], keys[n + by]] = [keys[n + by], keys[n]]; save(keys); draw([n + by, by]) }
    list.replaceChildren(...all.map(({title, sub, trail}, n) => {
      const up = round("up", `Move ${title} up`, () => move(n, -1)), down = round("down", `Move ${title} down`, () => move(n, 1))
      up.disabled = !n; down.disabled = n === all.length - 1
      if (focus?.[0] === n) queueMicrotask(() => (focus[1] < 0 ? [up, down] : [down, up]).find(b => !b.disabled)?.focus())
      return el("div", {}, el("span", {}, el("b", {}, title), ...(sub ? [el("small", {}, sub)] : [])), up, down, ...(trail ? [trail] : []))
    }))
  }
  draw()
  return list
}
/** What a page left behind before going to Plex's site, with the key to the approval if it came back with one. */
function backFromPlex(page: string) {
  const left = JSON.parse(sessionStorage.getItem("plex-for") ?? "null") as {page: string, address?: string, key?: string} | null
  if (left?.page !== page) return null
  sessionStorage.removeItem("plex-for")
  return left
}
const sides = matchMedia("(min-width:900px)")
sides.addEventListener("change", () => { if (document.body.dataset.page === "settings" && !document.querySelector("dialog[open]")) void route() })   // a window that got narrower or wider
/** Everything there is to set, as a list of what it opens. */
async function sections(): Promise<Kid[]> {
  const {name, email} = me!
  const [servers] = await Promise.all([api<{connections: Server[]}>("/api/connections"), knowSeerr()]), here = alone() ? await profiles().catch(() => null) : null   // an older app has none
  const hidden = home ? home.libraries.length - myLibraries().length : 0
  return [...expired(home?.errors ?? []),
    group(line({lead: pic("settings"), title: "General", sub: "Start page and language", href: "#/settings/general"}),
      line({lead: pic("look"), title: "Appearance", sub: "Theme, menu, Home page and text size", href: "#/settings/appearance"}),
      line({lead: pic("video"), title: "Video playback", sub: "Quality, audio and subtitle language", href: "#/settings/playback"}),
      line({lead: pic("library"), title: "Libraries", sub: hidden ? plural(hidden, "library hidden", "libraries hidden") : "Reorder and hide", href: "#/settings/libraries"}),
      ...(mayKeep && !TV ? [line({lead: pic("download"), title: "Downloads", sub: "Movies and episodes saved on this device", href: "#/settings/downloads"})] : [])),
    el("h2", {}, "Connections"), group(line({lead: pic("server"), title: "Media servers", sub: servers.connections.filter(watchable).map(c => c.name).join(", ") || "Plex, Jellyfin, Emby or Silo", href: "#/settings/servers"}),
      ...(me!.kids ? [] : [line({lead: pic("link"), title: "Services", sub: [...servers.connections.flatMap(c => TRACKERS[c.type]?.name ?? []), ...(seerr?.id ? ["Seerr"] : [])].join(", ") || "Trackers, requests, a calendar and more", href: "#/settings/services"})])),
    el("h2", {}, "Watch together"), group(line({lead: pic("people"), title: "Join with a code", sub: "Enter a friend's room code", href: "#/party"})),
    ...(alone() ? here ? [el("h2", {}, "Profile"), group(line({lead: avatar(name), title: name, sub: here.profiles.length > 1 ? "Switch, rename or add a PIN" : "Add a profile for each person", href: "#/settings/profiles"}))] : [] : [el("h2", {}, "Account"), group(line({lead: avatar(name), title: name, sub: email, href: "#/settings/account"}),
      ...(APP || DESKTOP ? [line({lead: pic("home"), title: "Change Mizly", sub: location.host, href: "mizly:servers"})] : []))]),
    ...moreSettings(), ...appLine(), aboutLine()]
}
const SETTINGS: Record<string, () => Page | Promise<Page>> = {
  async menu() { const lines = await sections(); return () => show(el("h1", {}, "Settings"), ...lines) },
  appearance: () => () => show(bar("Appearance", "#/settings"), group(
    line({title: "Theme and style", sub: [(themeOf(prefs.theme) ?? THEMES.charcoal).name, STYLES[prefs.style ?? "soft"]].filter(Boolean).join(", "), href: "#/settings/themes"}),
    line({title: "Menu", sub: "Position, style and buttons", href: "#/settings/buttons"}), line({title: "Home page", sub: "Banner, rows and posters", href: "#/settings/home"}), line({title: "Titles and text", sub: "Text size and title pages", href: "#/settings/titles"}),
    line({title: "Customize Mizly", sub: "Colors, style, Home and playback, step by step", href: "#/welcome"}),
    ...warmOptions(),
    option("Animations", "Less only fades. Automatic does what your device is set to", el("select", {className: "set", onchange: e => setPref("motion", e.target.value || undefined)}, ...MOTIONS.map(([value, text]) => el("option", {value, selected: (prefs.motion ?? "") === value}, text)))),
    option("Colors from artwork", "Matches the background to each title's artwork", onOff("color")),
    ...(TV ? [option("Screensaver", "Shows artwork and a clock after three minutes", onOff("saver"))] : []))),
  async playback() {
    const home = await homeOption()
    return () => show(bar("Video playback", "#/settings"), group(
      option("Quality", "Original starts fastest at home. High is 1080p at 8 Mbps, Medium 720p at 4, Low 480p at 1.5.", choose("quality", QUALITY)),
      option("Audio language", "Used when available", choose("audio", [["", "Server default"], ...Object.entries(LANGUAGES)])),
      option("Subtitles", "Used when available", choose("subs", [["", "Server default"], ["off", "Off"], ...Object.entries(LANGUAGES)])),
      ...wordOptions(),
      option("Skip intros automatically", "When your server has intro markers. Not in Watch together", flip("skipIntro")),
      option("Skip credits automatically", "Jumps to the next scene or episode", flip("skipCredits")),
      option("Ask if you're still watching", "Before the next episode, when nobody touched anything for 2 hours", flip("stillThere", true)),
      option("Next episode", "How long the countdown lasts", number("nextIn", 10, [[0, "Immediately"], ...[5, 10, 15, 30].map((n): [number, string] => [n, `${n} seconds`]), [-1, "Don't play automatically"]])),
      ...(mayNight() ? [option("Night mode", "Quieter loud scenes, clearer voices", flip("night"))] : [])),
      drop("More options", "Skip times, rewinding, sleep timer and picture", group(
        option("Back", "For the button, the arrow key and double tap", number("back", 10, SKIPS.map(n => [n, `${n} seconds`]))),
        option("Forward", "For the button and the arrow key. Double tap skips 10 seconds unless you change this", number("ahead", 30, SKIPS.map(n => [n, `${n} seconds`]))),
        ...(matchMedia("(any-pointer: fine)").matches && !TV ? [option("Mouse wheel", "Over the player", el("select", {className: "set", onchange: e => setPref("wheel", e.target.value || undefined)}, ...[["", "Does nothing"], ["volume", "Changes the volume"], ["skip", "Skips back and forward"]].map(([value, text]) => el("option", {value, selected: (prefs.wheel ?? "") === value}, text))))] : []),
        option("Rewind on resume", "", number("rewind", 0, [[0, "Off"], ...[3, 5, 10, 15, 30].map((n): [number, string] => [n, `${n} seconds`])])),
        option("Rewind after pausing", "When you press play again", number("again", 0, [[0, "Off"], ...[1, 2, 3, 5, 10].map((n): [number, string] => [n, n === 1 ? "1 second" : `${n} seconds`])])),
        option("Remember playback speed", "Use the same speed for the next title", flip("keepSpeed")),
        option("Automatic sleep timer", "Starts whenever you play something", number("sleep", 0, [[0, "Off"], ...SLEEPS.map((n): [number, string] => [n, `In ${n} minutes`])])),
        shapeOption(),
        ...(APP && OWN && !TV ? [option("Turn sideways when playing", "", flip("sideways", true))] : []),
        option("Show description when paused", "What the movie or episode is about", flip("pauseText")),
        ...(OWN?.rate ? [option("Match the TV's refresh rate", "Smoother motion. The screen may go black briefly when playback starts", el("input", {type: "checkbox", role: "switch", checked: store.get("rate") === "on", onchange: e => store.set("rate", e.target.checked ? "on" : "off")}))] : []),
        ...home)), ...ownSettings())
  },
  async libraries() {
    await wantHome()
    const hidden = () => prefs.hidden ?? [], names = new Map(home!.libraries.map(l => [l.server, l.serverName])), servers = allServers().sort((a, b) => turnOf(a) - turnOf(b))
    const of = (server: string) => myLibraries(true).filter(l => l.server === server)
    // The highest server's order counts first, and the others only add what it doesn't have.
    const list = (server: string) => ordered(() => of(server).map(l => ({key: libraryKey(l), title: l.title, trail:
      el("input", {type: "checkbox", role: "switch", ariaLabel: `Show ${l.title}`, checked: !hidden().includes(libraryKey(l)), onchange: e => setPref("hidden", [...hidden().filter(k => k !== libraryKey(l)), ...(e.target.checked ? [] : [libraryKey(l)])])})})),
      keys => setPref("order", servers.flatMap(s => s === server ? keys : of(s).map(libraryKey))))
    return () => show(bar("Libraries", "#/settings"), el("p", {className: "lead"}, servers.length ? "Hidden libraries don't appear in Libraries or on Home. Search still finds their titles." : "Add a server first."),
      ...(servers.length > 1 ? servers.map(s => drop(names.get(s)!, plural(of(s).length, "library", "libraries"), list(s))) : servers.map(list)))
  },
  async servers() {
    const [servers, team] = await Promise.all([api<{connections: Server[]}>("/api/connections"), isAdmin() && me!.role === "owner" ? api<Team>("/api/people") : null])
    servers.connections = servers.connections.filter(watchable)
    const order = () => servers.connections.map(c => ({key: c.id, title: c.name, sub: KINDS[c.type][0]})).sort((a, b) => turnOf(a.key) - turnOf(b.key))
    return () => show(bar("Media servers", "#/settings"), group(...servers.connections.map(c => serverLine(c, team?.people)), addLine()),
      ...(servers.connections.length > 1 ? [el("h2", {}, "Priority"), el("p", {className: "lead"}, "Titles on several servers play from the highest one. If it fails, the next one is used."), ordered(order, keys => { setPref("servers", keys); forgetHome() })] : []))
  },
  async account() {
    const [links, can] = await Promise.all([api<{providerId: string}[]>("/api/auth/list-accounts"), api<SignIns>("/api/auth/options")]), {name, email} = me!
    const google = links.some(a => a.providerId === "google") ? [line({lead: pic("key"), title: "Google", sub: "Connected"})]
      : can.google && !APP && !DESKTOP ? [line({lead: pic("key"), title: "Connect Google", sub: "Sign in with one tap next time", onclick: () => toGoogle("/api/auth/link-social", "/#/settings/account").catch(fail)})] : []
    const out = async () => { await api("/api/auth/sign-out", {}).catch(() => {}); forgetHome(); dropPrefs(); applyPrefs(); location.hash = "#/"; route() }
    return () => show(bar("Account", "#/settings"), el("div", {className: "me"}, avatar(name), el("div", {}, el("h2", {}, name), el("p", {}, email))), ...(google.length ? [group(...google)] : []), el("button", {onclick: out}, "Sign out"))
  },
}
function settingLines(all: Settings) {
  const s = all as Required<Settings>   // an admin gets only the first one
  const state = (on: unknown) => el("small", {}, on ? "On" : "Off")
  const save = (box: HTMLDialogElement, body: object) => api("/api/settings", body).then(() => refresh(box))
  const off = (what: "google" | "mail", label: string) => sureButton(label, "Tap again to turn it off", () => save(document.querySelector("dialog")!, {[what]: null}))
  const signUps = option("Anyone can create an account", "Off: only people you invite", el("input", {type: "checkbox", role: "switch", checked: s.open, onchange: e => api("/api/settings", {open: e.target.checked}).then(() => route()).catch(fail)}))
  if (!s.address) return [signUps]
  return [signUps,
    line({lead: pic("link"), title: "Main address", sub: s.address, onclick: () => {
      const here = location.origin
      const box: HTMLDialogElement = sheet("Main address", el("code", {}, s.address), el("p", {}, "Used in invite links and for Google. To change it, open Mizly at the new address and come back here."),
        ...(here === s.address ? [] : s.fixed ? [el("p", {}, "It's fixed by the PUBLIC_URL setting where Mizly runs.")]
          : [...(here.startsWith("https:") ? [el("p", {}, "After this, signing in at plain http addresses stops working.")] : []), el("button", {className: "main", onclick: () => save(box, {address: here}).catch(fail)}, `Use ${here}`)]))
    }}),
    ...(s.services ? [line({lead: pic("check"), title: "Trackers", sub: "Let people connect Trakt, Simkl, MDBList and Discord", trail: state(Object.keys(s.services).length || null), onclick: () => serviceKeys(s.services!, services => save(document.querySelector("dialog")!, {services}))})] : []),
    line({lead: pic("key"), title: "Google sign-in", sub: "Let people continue with Google", trail: state(s.google), onclick: () => {
      const id = field("Client ID", {value: s.google?.id ?? "", autocomplete: "off"}), key = field("Client secret", {type: "password", autocomplete: "off", required: !s.google, placeholder: s.google ? "Saved" : ""})
      const box: HTMLDialogElement = sheet("Google sign-in", el("p", {}, "In the Google Cloud console, make an OAuth client of type Web with this redirect address:"), el("code", {}, `${s.address}/api/auth/callback/google`),
        ...(s.address.startsWith("https:") ? [] : [el("p", {}, "Google only accepts https addresses, so set one as the main address first.")]),
        form([id, key], "Save", () => save(box, {google: {id: id.input.value, secret: key.input.value}})), ...(s.google ? [off("google", "Turn off Google sign-in")] : []))
    }}),
    line({lead: pic("mail"), title: "Email", sub: "Sends password resets", trail: state(s.mail), onclick: () => {
      const host = field("Mail server", {value: s.mail?.host ?? "", placeholder: "smtp.example.com"}), port = field("Port", {type: "number", min: 1, max: 65535, value: s.mail?.port ?? 465})
      const user = field("Username", {value: s.mail?.username ?? "", required: false, autocomplete: "off"}), pass = field("Password", {type: "password", autocomplete: "off", required: false, placeholder: s.mail ? "Saved" : ""})
      const from = field("Send from", {type: "email", value: s.mail?.from ?? ""})
      const box: HTMLDialogElement = sheet("Email", el("p", {}, "Without it, you can still make reset links for people yourself."), form([host, port, user, pass, from], "Save",
        () => save(box, {mail: {host: host.input.value, port: +port.input.value, username: user.input.value, password: pass.input.value, from: from.input.value}})), ...(s.mail ? [off("mail", "Turn off email")] : []))
    }})]
}

// ---------- getting around
function fail(e: unknown) {
  if (e instanceof Failure && e.status === 401) return login()
  show(...expired(home?.errors ?? []), el("div", {className: "empty"}, el("p", {className: "bad", role: "alert"}, away(e) ? "Couldn't reach the server" : reason(e)), el("button", {onclick: route}, "Try again")))
  const mine = visit
  if (away(e)) setTimeout(() => { if (mine === visit) void route() }, 1e4)   // it opens by itself once it can
}
const frame = (on: boolean) => { document.body.className = on ? "in" : ""; $("side").hidden = !on; if (!on) tint(); document.querySelector(".roombar")?.remove(); if (on && hosting) document.body.append(el("a", {className: "roombar", href: roomLink(hosting)}, icon("people"), "Back to your room")) }
const still_ = matchMedia("(prefers-reduced-motion: reduce)"), MOTIONS: [string, string][] = [["", "Automatic"], ["full", "Full"], ["less", "Less"], ["none", "None"]]
/** Whether nothing should move: what they chose here, or else what they told their device. */
/** A TV with a gigabyte or less, such as the smaller Fire TV sticks. Without animations it answers the remote sooner. */
const WEAK = TV && ((navigator as {deviceMemory?: number}).deviceMemory ?? 8) <= 1
const calm = {get matches() { return prefs.motion ? prefs.motion === "none" : WEAK || still_.matches }}
function wearMotion() { const d = document.documentElement.dataset, to = calm.matches ? "none" : prefs.motion === "less" ? "less" : ""; if (to) d.motion = to; else delete d.motion }
still_.addEventListener("change", wearMotion)
// Shows in the menu which page this is.
function mark() {
  const name = location.hash.slice(2).split("/")[0], usual = "#/" + (name === "connect" ? "settings" : name === "activity" ? "admin" : name === "request" ? "search" : name === "set" || name === "sets" ? "lib" : name)
  const all = [...$("side").querySelectorAll<HTMLAnchorElement>("a:not(.part,.mizly,.self,[role])")], at = (/^sets?$/.test(name) && all.find(a => a.hash.startsWith("#/sets"))?.hash) || usual, top = all.filter(a => /on-top|in-wide|\bone\b/.test(a.className)), lib = at === "#/lib" ? top.find(a => a.hash === location.hash) ?? (location.hash === "#/lib" ? top[0] : undefined) : undefined
  for (const a of all) a === lib || (a.hash === at || a.hash === location.hash) && !(lib && document.documentElement.dataset.side === "wide") ? a.setAttribute("aria-current", "page") : a.removeAttribute("aria-current")
}
let visit = 0, opened = false
/** The next picture of the same page comes through the one that's there, instead of taking its place at once. */
const gently = (paint: () => unknown) => { if (!("startViewTransition" in document) || calm.matches || mini || document.hidden) return void paint(); document.documentElement.dataset.way = ""; turnPage(paint) }
let passing: {skipTransition(): void} | null = null
const turnPage = (paint: () => unknown) => { const mine = visit, t = passing = document.startViewTransition(() => { if (mine === visit) paint() }); t.ready.catch(() => {}); t.finished.catch(() => {}).then(() => { if (passing === t) passing = null }) }
// What opens on top of the page while that changes would lie below the menu until it has changed.
addEventListener("beforetoggle", () => passing?.skipTransition(), true)
/** The menu that folds: open while somebody points at it or goes through it with the keyboard. A page that changes takes the pointer away for a moment, which doesn't count. Once they picked something it closes, and stays so until they come back to it. */
let folding: number | undefined, picked = false
const fold = (wait: number) => { clearTimeout(folding); folding = setTimeout(() => { if (passing) return fold(60); const over = $("side").matches(":hover"); picked &&= over; $("side").classList.toggle("out", over && !picked || !!$("side").querySelector(":focus-visible")) }, wait) }
for (const [what, wait] of [["pointerenter", 90], ["pointerleave", 140], ["focusin", 0], ["focusout", 0]] as const) $("side").addEventListener(what, () => fold(wait))
$("side").addEventListener("click", e => { if (e.detail) picked = true, fold(0) })   // not a key
/** Tells the app that these pages work, and offers newer ones once it has them. They come by themselves at the next start anyway. */
async function lookForNewer(wait = 1e4) {
  const {newer} = await api<{newer?: boolean}>("/api/opened", {}).catch(() => ({newer: false}))
  if (!newer) return void setTimeout(lookForNewer, wait, 6e4)   // the first ones come seconds after the start
  const bar: HTMLElement = el("div", {className: "newer", role: "status"}, el("span", {}, "New version ready"),
    el("button", {type: "button", className: "main", onclick: () => api("/api/renew", {}).then(() => location.reload(), e => toast(reason(e)))}, "Restart"), round("close", "Later", () => bar.remove()))
  document.body.append(bar)
}
history.scrollRestoration = "manual"   // or the old page jumps before the new one is there
const trail: {hash: string, y: number, left?: {page: Node[], at: number, on?: HTMLElement, top: number}}[] = []   // the pages they came through, and how far down they were. A long list stays as it was while they look at a title
let drawnFor: typeof trail[number] | undefined   // the one on the screen, which the next may still be loading for
/** Gives the page they are on another address. */
const rename = (hash: string) => { history.replaceState(null, "", hash); const here = trail.at(-1); if (here) here.hash = location.hash }
async function route() {
  const back = trail.at(-2)?.hash === location.hash, here = trail.at(-1)
  if (here && here.hash !== location.hash) { here.y = scrollY; if (here === drawnFor && ["lib", "search", "set"].includes(document.body.dataset.page!)) { const on = [...main.querySelectorAll<HTMLAnchorElement>(".card")].find(a => a.hash === location.hash); here.left = {page: [...main.childNodes], at: Date.now(), on, top: on?.getBoundingClientRect().top ?? 0} } }
  if (back) trail.pop(); else if (here?.hash !== location.hash) { trail.push({hash: location.hash, y: 0}); if (trail.length > 50) trail.shift() }
  const plex = new URLSearchParams(location.search).get("plex")   // back from Plex's site
  if (plex) sessionStorage.removeItem("plex-went")
  if (plex) {
    const want = JSON.parse(sessionStorage.getItem("plex-for") ?? "null") as {page: string} | null
    if (want) sessionStorage.setItem("plex-for", JSON.stringify({...want, key: plex}))
    history.replaceState(null, "", want ? "/#/" + want.page : "/#/connect/plex/" + encodeURIComponent(plex))
  }
  const mine = ++visit, [name = "", ...args] = location.hash.slice(2).split("/").map(decodeURIComponent)
  leaveRoom(); if (!mini) closePlayer(); if (copies.size > 100) copies.clear()
  for (const box of document.querySelectorAll("dialog")) { box.onclose = null; box.remove() }
  if (PUBLIC.includes(name)) return pages[name](...args)
  // The old page stays until the new one is ready; only a very slow one says so.
  const slow = setTimeout(() => mine === visit && show(el("p", {className: "empty", role: "status"}, "Still loading…")), 3000)
  try {
    if (!home && name) { await loadMe(); wantHome().catch(() => {}) }
    if (!name) try {   // signed in through a room's link: on to that room
      const to = sessionStorage.getItem("invited")
      if (to) { await loadMe(); sessionStorage.removeItem("invited"); if (mine === visit) location.replace(to); return }
    } catch (e) { if (e instanceof Failure) throw e }
    if (me?.kids && !["", "lib", "search", "item", "person", "settings"].includes(name)) return location.replace("#/")
    // Back to a list: it is where they left it. Not after a while, or once they changed a setting, because then it may look different.
    if (!["item", "person"].includes(name) && !back) for (const t of trail) delete t.left
    const left = back ? trail.at(-1)!.left : undefined
    if (name && !pages[name]) return location.replace("#/")   // an old link, or a typing mistake
    const render = left && Date.now() - left.at < 9e5 ? () => { show(...left.page as Kid[]); for (const a of main.querySelectorAll<HTMLElement>(".card")) heardNews(a) } : await pages[name](...args)
    if (mine !== visit) return   // the person already moved on
    if (!render) return   // on the way to Plex
    const paint = () => {
      frame(true); render()
      if (!main.querySelector(".hero")) tint()
      document.body.dataset.page = name; drawnFor = trail.at(-1)
      mark()
      scrollTo(0, back ? trail.at(-1)!.y : 0); main.scrollTo(0, 0)
      if (left?.on?.isConnected) { left.on.focus({preventScroll: true}); scrollBy(0, left.on.getBoundingClientRect().top - left.top) }   // the remote is where it was too
      if (alone() && !opened) { opened = true; lookForNewer() }
    }
    document.documentElement.dataset.way = prefs.motion === "less" ? "" : name === "item" && !back ? "in" : back && document.body.dataset.page === "item" ? "back" : ""   // on a phone a title slides over the page it came from
    "startViewTransition" in document && !calm.matches && !mini && drawn++ && main.scrollHeight < innerHeight * 12 ? turnPage(paint) : paint()   // somebody quick already opened the next page
  } catch (e) { if (mine === visit) fail(e) } finally { clearTimeout(slow) }
}

let drawn = 0   // pages so far. The first one has nothing to fade from and would only show later, and a very long one takes too long to copy
addEventListener("hashchange", route)
// Home is never from hours ago: back after a while, it looks again, and someone who scrolled stays where they are.
let leftAt = 0
document.addEventListener("visibilitychange", async () => {
  if (document.hidden) { leftAt = Date.now(); return }
  if (!leftAt || Date.now() - leftAt < STALE || document.body.dataset.page !== "" || !document.body.classList.contains("in") || !$("player").hidden || document.querySelector("dialog[open]")) return
  const mine = visit, was = store.get("home")
  try {
    const now = await freshHome(), paint = store.get("home") !== was && await homePage(now)
    if (!paint || mine !== visit || !$("player").hidden) return
    const y = scrollY, on = (document.activeElement as HTMLAnchorElement).hash
    paint(); mark(); scrollTo(0, y); if (on) [...main.querySelectorAll("a")].find(a => a.hash === on)?.focus({preventScroll: true})
  } catch {}   // it stays as it was, and the next visit says what's wrong
})
addEventListener("DOMContentLoaded", () => { if (!location.hash && prefs.start && !location.search) history.replaceState(null, "", "#/" + prefs.start); void Promise.race([speak().catch(() => {}), new Promise(ok => setTimeout(ok, 1500))]).then(() => route()) })
