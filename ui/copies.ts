// The same title on several servers shows up once. It plays from the server that is highest in the person's own order, and the others stand by.
type Copy = {server: string, id: string, serverName: string}
const keyOf = (i: {server: string, id: string}) => i.server + "/" + i.id
const allServers = () => [...new Set(home?.libraries.map(l => l.server) ?? prefs.servers ?? [])]
/** Lower goes first. Servers nobody has placed yet come after the others, in the order they were added. */
const turnOf = (server: string) => { const n = (prefs.servers ?? []).indexOf(server); return n < 0 ? 1000 + allServers().indexOf(server) : n }

/** Whether two titles have the same public id, like "tmdb:603". Undefined when they have no database in common. */
function agree(a: string[] = [], b: string[] = []) {
  if (a.some(x => b.includes(x))) return true
  return a.some(x => b.some(y => y.startsWith(x.slice(0, x.indexOf(":") + 1)))) ? false : undefined
}
// Without ids everything has to match, because two titles as one is worse than one title twice.
const sameTitle = (a: Card, b: Card) => a.kind === b.kind && (agree(a.ids, b.ids)
  ?? (a.title.toLowerCase() === b.title.toLowerCase() && (a.kind === "episode" ? !!a.code && a.code === b.code : !!a.sub && a.sub === b.sub)))

/** Puts titles together one by one. It says where each belongs in the list, or null if it's there already. */
function joining() {
  const out: Card[] = [], near = new Map<string, number[]>()   // by id and by name, so a big library doesn't compare everything with everything
  const keys = (i: Card) => [i.title.toLowerCase(), ...(i.ids ?? [])].map(k => i.kind + " " + k)
  const add = (i: Card) => {
    const places = [...new Set(keys(i).flatMap(k => near.get(k) ?? []))].sort((a, b) => a - b)
    if (places.some(n => keyOf(out[n]) === keyOf(i) || out[n].also?.some(a => keyOf(a) === keyOf(i)))) return null
    // Twice on one server stays twice: those are two files that somebody keeps on purpose.
    let n = places.find(n => out[n].server !== i.server && !out[n].also?.some(a => a.server === i.server) && sameTitle(out[n], i)) ?? -1
    if (n < 0) { n = out.length; out.push(i) }
    else {
      const o = out[n], [first, then] = turnOf(i.server) < turnOf(o.server) ? [i, o] : [o, i]
      out[n] = {...first, percent: Math.max(o.percent, i.percent), seen: o.seen || i.seen, also: [...(first.also ?? []), {server: then.server, id: then.id, serverName: then.serverName}, ...(then.also ?? [])]}
    }
    for (const k of keys(i)) near.set(k, [...near.get(k) ?? [], n])
    return n
  }
  return {out, add}
}
function oneEach(items: Card[]) {
  const all = joining()
  items.forEach(all.add)
  return all.out
}
/** Rows that every server has, like Continue Watching, become one. */
function oneRowEach(rows: Shelf[]) {
  const by = new Map<string, Shelf[]>()
  for (const r of rows) by.set(r.title, [...by.get(r.title) ?? [], r])
  return [...by.values()].map(same => {
    if (same.length < 2) return same[0]
    const longest = Math.max(...same.map(r => r.items.length)), items = Array.from({length: longest}, (_, n) => same.flatMap(r => r.items[n] ?? [])).flat()
    return {title: same[0].title, serverName: same.every(r => r.serverName === same[0].serverName) ? same[0].serverName : "", items: oneEach(items)}
  })
}

// ---------- one title
const standIns = new Map<string, Copy[]>()   // what a poster on the screen knows, for when its first server doesn't answer
const copies = new Map<string, {found: Item[], all: Promise<Item[]>}>()   // forgotten with each page, because places in a film change
/** The same title on the other servers, best one first. */
function copiesOf(i: Item) {
  const known = copies.get(keyOf(i))
  if (known) return known.all
  const mine: {found: Item[], all: Promise<Item[]>} = {found: [], all: findCopies(i).then(found => mine.found = found, () => [])}
  copies.set(keyOf(i), mine)
  return mine.all
}
const namesakes = (q: string, server: string) => soon<{items: Card[]}>("/api/search?" + new URLSearchParams({q, server}))
async function findCopies(i: Item) {
  await wantHome()
  const others = allServers().filter(s => s !== i.server)
  if (!others.length) return []
  const whole = i.kind === "episode" ? await soonItem(i.server, i.poster) : i   // an episode is found through its show
  const found = await Promise.all(others.map(async server => {
    try {
      const {items} = await namesakes(whole.title, server), hit = items.find(c => sameTitle(c, whole))
      const there = hit && await soonItem(server, hit.id)
      if (!there || i.kind !== "episode") return there
      const e = there.episodes.find(e => codeOf(e) === i.code), one = e && await soonItem(server, e.id)
      return one && agree(one.ids, i.ids) !== false ? one : undefined   // some shows are numbered differently from server to server
    } catch { return undefined }
  }))
  return found.filter(c => !!c).sort((a, b) => turnOf(a.server) - turnOf(b.server))
}
const codeOf = (e: Episode) => e.season == null || e.episode == null ? "" : `S${e.season} E${e.episode}`
const sameLength = (a: Item, b: Item) => Math.abs(a.length - b.length) < 120   // another cut has other places

/** Gets a title ready that somebody is about to open. Its poster has its name, so the other servers are asked at the same time. */
function getReady(i: Card) {
  if (home && i.kind !== "episode") for (const s of allServers()) if (s !== i.server) namesakes(i.title, s).catch(() => {})
  bestCopy(i.server, i.id, i.kind).catch(() => {})
}
/** A title from the highest server that has it. */
async function bestCopy(server: string, id: string, kind?: string) {
  const i = await soonItem(server, id, kind).catch(async e => {
    for (const c of standIns.get(keyOf({server, id})) ?? []) { const got = await soonItem(c.server, c.id).catch(() => null); if (got) return got }
    throw e
  })
  if (allServers().every(s => turnOf(i.server) <= turnOf(s))) return i
  const [best] = await Promise.race([copiesOf(i), new Promise<Item[]>(ok => setTimeout(ok, 1500, []))])
  return best && turnOf(best.server) < turnOf(i.server) ? best : i
}
/** A show's episodes, with the ones that only another server has. */
function allEpisodes(show: Item, others: Item[]) {
  const all: (Episode & {server: string})[] = show.episodes.map(e => ({...e, server: show.server})), have = new Set(all.map(codeOf))
  for (const o of others) for (const e of o.episodes) { const code = codeOf(e); if (code && !have.has(code)) { have.add(code); all.push({...e, server: o.server}) } }
  return all.length === show.episodes.length ? all : all.sort((a, b) => (a.season ?? 1e4) - (b.season ?? 1e4) || (a.episode ?? 1e4) - (b.episode ?? 1e4))
}
/** The other servers go on from the same place too. */
function tellOthers(i: Item, {at, length}: Where) {
  const also = (copies.get(keyOf(i))?.found ?? []).filter(c => sameLength(c, i)).map(({server, id}) => ({server, id}))
  if (also.length && at > 0) return fetch("/api/watched", {method: "POST", keepalive: true, headers: {"Content-Type": "application/json"}, body: JSON.stringify({at, length, also})}).catch(() => {})
}
const gaveUp = new Set<string>()   // copies of what's on the screen that didn't play
/** Goes on with the next server's copy. Gives false when there is none left. */
async function nextCopy(i: Item, source: Source, at: number) {
  const mine = session
  gaveUp.add(keyOf(i))
  for (const c of await copiesOf(i)) {
    if (mine !== session) return true   // the person already did something else
    if (gaveUp.has(keyOf(c))) continue
    toast(`${i.serverName} couldn't play this, so it comes from ${c.serverName}`)
    staySmall = mini
    openPlayer(titleOf(c), {server: c.server, id: c.id, audio: like(i.audio, source.audio, c.audio), sub: like(i.subs, source.sub, c.subs), ...(c.version && {file: c.version})}, at, c).then(() => { if (!room) video.play().catch(() => {}) }).catch(playerFail)
    return true
  }
  return mine !== session
}
/** The track in the same language as the chosen one. */
const like = (from: Track[], id: string | null | undefined, to: Track[]) => { const t = from.find(t => t.id === id); return t && (to.find(x => x.label === t.label) ?? to.find(x => x.lang === t.lang))?.id || null }

// ---------- libraries
/** Libraries with the same name are one, on whichever server they are. The usual names for all movies and all shows count as the same, in any of these languages. */
const libraryName = (l: Library) => /^(movies?|films?|filme|filmes|pel[ií]culas|cine|filmy|elokuvat|фильмы|映画|电影|電影|영화)$/i.test(l.title.trim()) ? "movies"
  : /^(tv|tv[ -]?(shows?|series|serier)|shows?|series?|serien|s[ée]ries|serie ?tv|s[ée]ries tv|serier|seriale|sarjat|сериалы|ドラマ|电视剧|電視劇|드라마)$/i.test(l.title.trim()) ? "shows" : l.title.trim().toLowerCase()
const sameName = (all: Library[]) => { const by = new Map<string, Library[]>(); for (const l of all) { const k = l.kind + " " + libraryName(l); by.set(k, [...by.get(k) ?? [], l]) } return [...by.values()] }
const byName = new Intl.Collator(undefined, {numeric: true}), sorted = (i: Card) => i.title.replace(/^(the|a|an) /i, "")
type Look = {sort: "" | "added" | "released" | "rating", genre: string, unseen: boolean, from?: string}
/** Whether a comes before b: by name, or the highest first by what the servers sorted them by. */
const goesFirst = (a: Card, b: Card) => (a.order ?? "") === (b.order ?? "") ? byName.compare(sorted(a), sorted(b)) < 0 : (a.order ?? "") > (b.order ?? "")
/** Reads several libraries as one, in the order that's asked for. Each server sorts its own, so only the next title of each has to be compared. */
function readLibraries(libraries: Library[], {sort, genre, unseen, from: letter}: Look) {
  const from = libraries.map(lib => ({lib, start: 0, more: true, next: [] as Card[]})), all = joining()
  /** Gives the places in the list that are new or changed. */
  const read = async (most = 60) => {
    const changed = new Set<number>(), errors: unknown[] = []
    while (changed.size < most) {
      await Promise.all(from.filter(f => f.more && !f.next.length).map(async f => {
        try {
          const d = await (f.start ? api : soon)<{items: Card[], more: boolean, next?: number}>(`/api/library?${new URLSearchParams({server: f.lib.server, id: f.lib.id, kind: f.lib.kind, start: String(f.start), ...(sort && {sort}), ...(genre && {genre}), ...(unseen && {unseen: ""}), ...(letter && !sort && {from: letter})})}`)
          f.next = [...d.items]; f.more = d.more && (d.next ?? f.start + d.items.length) > f.start; f.start = d.next ?? f.start + d.items.length
        } catch (e) { f.more = false; errors.push(e); if (libraries.length > 1) toast(`Can't reach ${f.lib.serverName}. Its titles aren't shown`) }
      }))
      const ready = from.filter(f => f.next.length)
      if (!ready.length) { if (from.some(f => f.more)) continue; break }   // in kids mode a whole page can be left out
      const n = all.add(ready.reduce((a, b) => goesFirst(b.next[0], a.next[0]) ? b : a).next.shift()!)
      if (n !== null) changed.add(n)
    }
    if (errors.length === from.length && !all.out.length) throw errors[0]
    return {changed: [...changed].sort((a, b) => a - b), more: from.some(f => f.more || f.next.length)}
  }
  return {out: all.out, read}
}
/** What these libraries can be narrowed down to, or null when this Mizly is too old for that. A server that doesn't answer has none. */
async function genresOf(libraries: Library[]) {
  const all = await Promise.all(libraries.map(l => soon<{genres: string[]}>("/api/genres?" + new URLSearchParams({server: l.server, id: l.id, kind: l.kind})).then(d => d.genres, e => e instanceof Failure && e.status === 404 ? null : [])))
  if (all.includes(null)) return null
  return [...new Map(all.flatMap(g => g!).map(g => [g.toLowerCase(), g])).values()].sort(byName.compare)
}
const looks = new Map<string, Look>()   // how each library was last looked at, until Mizly is closed
