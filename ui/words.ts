// Menus in other languages. The pages are written in English, and lang.txt has each text in the others. What comes onto the page in English is exchanged before anyone sees it,
// so no other part of the page has to know about it. Names of titles, servers and people stay as they are.
const TONGUES: Record<string, string> = {en: "English", es: "Español", fr: "Français", de: "Deutsch", pt: "Português", zh: "中文", ja: "日本語", ko: "한국어", id: "Bahasa Indonesia", ms: "Bahasa Melayu"}
const tongue = () => prefs.lang && TONGUES[prefs.lang] ? prefs.lang : TONGUES[navigator.language.slice(0, 2)] ? navigator.language.slice(0, 2) : "en"
let exact = new Map<string, string>(), loose: [RegExp, string, number][] = [], speaking = "en"
const theirs = new Set<string>()   // texts that came from a server, such as a film called Home
const done_ = new WeakMap<Node, string>(), before = new WeakMap<Node, string>()   // what this wrote, and what stood there

function inTongue(s: string, deep = 0): string {
  const text = s.trim()
  if (speaking === "en" || text.length < 2 || text.length > 600 || theirs.has(text)) return s
  let got = exact.get(text)
  if (got === undefined && deep < 3) for (const [like, to, fixed] of loose) {
    if (text.length < fixed || fixed < 7 && text.includes("  ")) continue   // two spaces: a title with its year or episode, which may well begin with "On"
    const m = like.exec(text)
    if (m) { let n = 0; got = to.replace(/\{(\d?)\}/g, (_, k) => inTongue(m[k ? +k : ++n] ?? "", deep + 1)); break }
  }
  return got === undefined ? s : s.replace(text, () => got)
}
const NAMED = ["aria-label", "title", "placeholder"]
function exchange(n: Node) {
  if (n instanceof Text) {
    const now = n.data
    if (now === done_.get(n) || !now.trim() || n.parentElement?.closest("[translate=no],script,style,textarea")) return
    const to = inTongue(now)
    before.set(n, now); done_.set(n, to)
    if (to !== now) n.data = to
  } else if (n instanceof Element) {
    if (n.closest("[translate=no]")) return
    named(n); for (const c of n.querySelectorAll("[aria-label],[title],[placeholder]")) named(c)
    const all = document.createTreeWalker(n, NodeFilter.SHOW_TEXT), texts: Node[] = []
    while (all.nextNode()) texts.push(all.currentNode)
    texts.forEach(exchange)
  }
}
const written = new WeakMap<Element, Record<string, [string, string]>>()   // the attributes: in English, and as they are now
function named(e: Element) {
  for (const a of NAMED) {
    const now = e.getAttribute(a), had = written.get(e)?.[a]
    if (!now || had?.[1] === now) continue
    const to = inTongue(now)
    written.set(e, {...written.get(e), [a]: [now, to]})
    if (to !== now) e.setAttribute(a, to)
  }
}
const reader = new MutationObserver(all => { for (const m of all) { if (m.type === "attributes") named(m.target as Element); else if (m.type === "characterData") exchange(m.target); else m.addedNodes.forEach(exchange) } })
/** Reads the texts for a language, and starts exchanging them. Going back to English takes a fresh page. */
async function speak() {
  const to = tongue()
  document.documentElement.translate = to !== navigator.language.slice(0, 2) || to !== "en"   // already in their language, so a browser's translator only makes it worse
  if (to === speaking) return
  if (to === "en" || speaking !== "en") return location.reload()
  const brought = (window as {mizlyWords?: string}).mizlyWords   // apps on TVs bring them along
  const lines = (brought ?? await (await fetch("/lang.txt")).text()).split("\n").filter(l => l && !l.startsWith("#")), at = lines[0]?.split("|").indexOf(to) ?? -1
  if (at < 1) return
  exact = new Map(); loose = []
  for (const line of lines.slice(1)) {
    const all = line.split("|"), from = all[0].trim(), words = all[at]
    if (!from || !words) continue
    if (!from.includes("{}")) exact.set(from, words)
    else loose.push([new RegExp("^" + from.split("{}").map(p => p.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("(.*?)") + "$", "s"), words, from.replaceAll("{}", "").length])
  }
  loose.sort((a, b) => b[2] - a[2])   // the one that says most goes first
  speaking = to; document.documentElement.lang = to
  reader.observe(document.documentElement, {subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: NAMED})
  exchange(document.body)
}
/** Remembers what comes from a server, so it isn't taken for one of Mizly's own words. */
function notOurs(d: any): void {
  if (!d || typeof d !== "object") return
  if (Array.isArray(d)) return d.forEach(notOurs)
  const own = "id" in d || "ids" in d || "server" in d || "member" in d || "role" in d
  for (const [k, v] of Object.entries(d)) typeof v === "string" ? own && /^(title|name|sub|label|serverName|overview|role|who)$/.test(k) && v.length > 1 && theirs.add(v) : notOurs(v)
}
