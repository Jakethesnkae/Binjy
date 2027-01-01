// Watch together with a room code, over Open Watch Party (openwatch.party). It needs no account: everyone plays the title from their own server, in Mizly or in
// another app that speaks it, and the relay only carries names, what is on and where it is. Mizly's own rooms (room.ts) go first where there is a Mizly server.
type Ids = Record<string, string>
type Media = {kind: "movie" | "episode" | "video", title: string, year?: number, ids?: Ids, series?: {title: string, year?: number, ids?: Ids}, season?: number, episode?: number, durationMs: number}
type Found = {id: string, ref: Item, durationMs?: number}
type Member = {peerId: string, name: string, client: string, host: boolean, match: {state: "searching" | "matched" | "mismatched" | "unavailable", deltaMs?: number} | null}
type PartyState = {peerId: string | null, isHost: boolean, media: Media | null, match: Member["match"], choice: Found | null, mismatch: {candidate: Found, deltaMs: number} | null,
  room: {rev: number, code: string, epoch: number, phase: "idle" | "paused" | "waiting" | "playing", positionMs: number, control: "host" | "everyone", autoplay: boolean, waitingOn: string[], participants: Member[]} | null}
type PartyEvent = {type: "action", kind: string} | {type: "ended", reason: string} | {type: "error", error: {code: string}} | {type: "playBlocked" | "participantJoined" | "participantLeft" | "resolveFailed"}
type Party = {state: PartyState, on(what: "state" | "event", heard: (e: any) => void): void, create(): Promise<string>, join(code: string): Promise<void>, leave(): void, close(): Promise<void>, roomPositionMs(): number | null,
  acceptMismatch(): void, attachPlayer(player: object, ref: Item): void, detachPlayer(player?: object): Promise<void>, playerChanged(): void, play(): void, pause(): void, seek(ms: number): void,
  setMedia(media: Media, ref: Item, at?: number, autoplay?: boolean): void, setControl(who: "host" | "everyone"): void}
type PartyLib = {Relays: {public(): object}, WatchParty: new (o: object) => Party, videoAdapter(video: HTMLVideoElement): object, formatCode(code: string): string}

type Club = {party: Party, room: Room, lib: PartyLib, player: object | null, holds?: Item, media: Media | null, item: Item | null, tracks: Tracks | null, at: number, epoch: number, begun: boolean, fine: Set<string>, next: {title: string, at: number, timer: number} | null}
let club: Club | null = null   // stays while its host looks for something else to watch
let wanted: {item: Item, tracks?: Tracks | null} | null = null   // what the room that's being made is for

let partyLib: Promise<PartyLib & {relays: object}> | undefined
const loadParty = () => partyLib ??= (async () => {
  // What the library uses and an older in-app browser may lack.
  const P = Promise as any, S = String.prototype as any
  P.withResolvers ??= () => { let resolve, reject; const promise = new Promise((a, b) => { resolve = a; reject = b }); return {promise, resolve, reject} }
  S.isWellFormed ??= function (this: string) { return !/\p{Surrogate}/u.test(this) }
  const lib = await import(new URL("/lib/openwatchparty-1.4.0.js", location.href).href) as PartyLib
  return {...lib, relays: lib.Relays.public()}
})().catch(e => { partyLib = undefined; throw e })

const PARTY_SAYS: Record<string, string> = {room_not_found: "There's no room with this code. Check it, or ask for a new one.", invalid_code: "A code has 6 letters and numbers, like K7M-Q2X.", room_full: "This room is full.",
  room_locked: "The host doesn't let anyone else in.", rate_limited: "Too many tries from here. Wait a moment.", forbidden: "Only the host can do that", unreachable: "The watch party service isn't answering. Try again in a moment.", relay_full: "The watch party service is full. Try again later."}
const partySays = (e: unknown) => { const code = (e as {code?: string})?.code; return code ? PARTY_SAYS[code] ?? "That didn't work in this room" : reason(e) }

// ---------- making, joining and leaving
async function openClub(name: string, code?: string) {
  await shutClub()
  const lib = await loadParty(), {version} = await api<{version?: string}>("/api/version").catch(() => ({version: ""}))
  const party = new lib.WatchParty({relays: lib.relays, client: "Mizly/" + (version || "1"), name: name.trim().slice(0, 32), resolver: {resolve: findMine}})
  const c: Club = club = {party, lib, room: {me: {room: "", member: "", name, host: ""}, is: null, take: 0, stop: new AbortController(), club: true}, player: null, media: null, item: null, tracks: null, at: 0, epoch: -1, begun: false, fine: new Set(), next: null}
  party.on("state", () => { if (c === club) heardClub() })
  party.on("event", (e: PartyEvent) => { if (c === club) partyEvent(e) })
  try { c.room.me.room = code ? (await party.join(code), party.state.room!.code) : await party.create() }
  catch (e) { await shutClub(); throw Error(partySays(e)) }
  store.set("name", name)
}
async function shutClub() {
  const c = club
  if (!c) return
  club = null; clearTimeout(c.next?.timer)
  if (hosting?.club) setHosting(null)
  await c.party.close().catch(() => {})
}
const setDown = () => { const c = club; if (c?.player) { c.party.detachPlayer(c.player).catch(() => {}); c.player = null } }
function enterClub() {
  leaveRoom()
  const c = club!
  room = c.room; room.is = null; room.take = 0; room.drawn = room.names = undefined
  clocks.push({trip: 0, off: 0})   // the library keeps the clocks, so here it's this device's own
  room.tick = setInterval(() => { if (room?.is?.next) dress() }, 400)
  heardClub()
}
/** Asks for a name first if there is none yet, because the others see it. */
async function makeClub(item: Item, tracks?: Tracks | null) {
  wanted = {item, tracks}
  const name = store.get("name") || (alone() ? "" : me!.name)
  if (!name) { location.hash = "#/party/new"; return }
  await startClub(name)
}
async function startClub(name: string) {
  const {item, tracks} = wanted!
  await openClub(name)
  setHosting({room: club!.room.me.room, host: "", club: true, name})
  club!.party.setControl("everyone")   // as in Mizly's own rooms
  await pickFor(item, tracks)   // also remembers which episode it is, so the next one follows
  wanted = null
  location.hash = "#/party/" + club!.room.me.room
}
const aboutParty = () => el("small", {}, "Everyone plays the title from their own server. The room runs through openwatch.party, which sees your name here, the title and where you are in it. It never sees your servers.")
function partyPage(code = "") {
  if (club && code !== "new" && (!code || code === club.room.me.room)) return enterClub()
  const name = field("Your name", {maxLength: 30, value: store.get("name") ?? (alone() ? "" : me?.name ?? ""), autocomplete: "nickname"})
  if (code === "new" && wanted) return void gate("Watch together", [name, el("button", {className: "main"}, "Create a room"), aboutParty(), el("a", {href: itemLink(wanted.item), className: "quiet"}, "Back")], () => startClub(name.input.value))
  const typed = field("Room code", {value: code === "new" ? "" : code, maxLength: 12, autocapitalize: "characters", autocomplete: "off", spellcheck: false, placeholder: "K7M-Q2X"})
  gate("Join with a code", [typed, name, el("button", {className: "main"}, "Join the room"), aboutParty(), el("a", {href: "#/", className: "quiet"}, "Back to Home")], async () => {
    await openClub(name.input.value, typed.input.value)
    const to = "#/party/" + club!.room.me.room
    if (location.hash === to) enterClub(); else location.hash = to
  })
}
function partyEvent(e: PartyEvent) {
  if (e.type === "error") toast(partySays(e.error))
  if (e.type === "playBlocked" && room?.club) { room.refused = true; dress(); state(); wake() }
  if (e.type === "action" && e.kind === "ended") roomNext()
  if (e.type === "ended" && e.reason !== "left") {
    const here = !!room?.club
    void shutClub()
    if (here) roomOver(e.reason === "kicked" ? "The host took you out of the room" : e.reason === "lost" ? "The connection to the room was lost" : undefined, "Ask for a new code, or go on by yourself.")
  }
}

// ---------- one title, on everyone's own server
const idsOf = (i: Card) => { const ids = Object.fromEntries((i.ids ?? []).map(x => [x.slice(0, x.indexOf(":")), x.slice(x.indexOf(":") + 1)]).filter(([k]) => ["imdb", "tmdb", "tvdb"].includes(k))); return Object.keys(ids).length ? {ids} : {} }
const whole = (n: unknown) => Number.isInteger(n) && Number(n) > 0 ? Number(n) : undefined
async function mediaOf(i: Item): Promise<Media> {
  const durationMs = Math.max(1, Math.round(i.length * 1000)), only = <T extends object>(o: T) => Object.fromEntries(Object.entries(o).filter(([, v]) => v !== undefined)) as T
  if (i.kind !== "episode") return only({kind: "movie" as const, title: i.title, year: whole(i.year), ...idsOf(i), durationMs})
  const show = await getItem(i.server, i.poster), [, season, episode] = i.code.match(/^S(\d+) E(\d+)$/) ?? []
  return only({kind: "episode" as const, title: i.sub || i.code || i.title, ...idsOf(i), series: only({title: i.title, year: whole(show.year), ...idsOf(show)}), season: season ? +season : undefined, episode: episode ? +episode : undefined, durationMs})
}
/** The title on this person's servers, the best one first. What the others sent is only ever searched for. */
async function findMine(m: Media, signal: AbortSignal): Promise<Found[]> {
  const one = m.kind === "episode" ? m.series : m
  if (m.kind === "video" || !one) return []
  const like = {kind: m.kind === "movie" ? "movie" : "show", title: one.title, sub: one.year ? String(one.year) : "", code: "", ids: Object.entries(one.ids ?? {}).map(x => x.join(":"))} as Card
  await wantHome()
  const found = await Promise.all(allServers().map(async server => {
    try {
      const {items} = await api<{items: Card[]}>("/api/search?" + new URLSearchParams({q: one.title, server}), undefined, signal)
      return await Promise.all(items.filter(c => sameTitle(c, like)).slice(0, 3).map(async c => {
        const there = await getItem(server, c.id)
        if (m.kind === "movie") return there
        const e = there.episodes.find(e => e.season === m.season && e.episode === m.episode)
        return e && await getItem(server, e.id)
      }))
    } catch { return [] }
  }))
  return found.flat().filter(i => !!i).sort((a, b) => turnOf(a.server) - turnOf(b.server)).map(i => ({id: keyOf(i), ref: i, ...(i.length > 0 && {durationMs: Math.round(i.length * 1000)})}))
}

// ---------- following, and what someone does
const VIDEO_NEWS = ["loadeddata", "canplay", "playing", "waiting", "seeked", "durationchange", "ended", "emptied"]
for (const e of VIDEO_NEWS) video.addEventListener(e, () => { if (club?.player) club.party.playerChanged() })
/** The room as the rest of the page knows rooms. */
function heardClub() {
  const c = club!, s = c.party.state, r = s.room
  if (!r) return
  if (r.epoch !== c.epoch) { c.epoch = r.epoch; c.begun = false }
  if (r.phase === "playing" || r.phase === "waiting" && r.autoplay || r.phase === "paused" && r.positionMs > 0) c.begun = true
  if (s.mismatch && c.fine.has(s.mismatch.candidate.id)) return c.party.acceptMismatch()   // they already said yes to this one
  if (s.isHost !== !!hosting?.club) setHosting(s.isHost ? {room: r.code, host: "", club: true} : null)   // the host may leave, and then it's someone else
  if (!room?.club) return
  const names = (ids: string[]) => ids.flatMap(id => r.participants.find(p => p.peerId === id)?.name ?? [])
  heard({now: performance.now(), step: r.rev, take: r.epoch, started: c.begun && !!s.choice, playing: r.phase === "playing", waiting: r.phase === "waiting", pos: r.positionMs / 1000, at: performance.now(), title: s.choice ? titleOf(s.choice.ref) : "", poster: "",
    people: r.participants.map(p => ({name: p.name, host: p.host, ready: p.match?.state === "matched", you: p.peerId === s.peerId})), missing: names(r.waitingOn), host: s.isHost, everyone: r.control === "everyone", next: c.next})
}
function pickUp(ref: Item) {
  const c = club!
  setDown()
  c.holds = ref; c.player = c.lib.videoAdapter(video)
  c.party.attachPlayer(c.player, ref)
}
/** Opens this person's own copy. The library then keeps it with the others. */
function openClubFilm() {
  const c = club!, i = c.party.state.choice!.ref
  if (!c.player || c.holds !== i) pickUp(i)   // each time someone starts, the library finds the title anew
  openPlayer(titleOf(i), {server: i.server, id: i.id, ...(c.item === i && c.tracks || usualTracks(i))}, roomPlace(), i).catch(e => { setDown(); playerFail(e) })
}
function clubAct(what: string, more: {pos?: number, on?: boolean}) {
  const c = club!, {party, media, item} = c
  try {
    if (what === "start" && media && item) { pickUp(item); party.setMedia(media, item, c.at, true) }   // picked up first, so the room sees somebody at the player
    if (what === "lobby" && media && item) { c.at = Math.round((party.roomPositionMs() ?? 0)); setDown(); party.setMedia(media, item, 0, false) }
    if (what === "stay") { clearTimeout(c.next?.timer); c.next = null; heardClub() }
    if (what === "everyone") party.setControl(more.on ? "everyone" : "host")
    if (what === "play") party.play()
    if (what === "pause") party.pause()
    if (what === "seek") party.seek(Math.round(more.pos! * 1000))
  } catch (e) { toast(partySays(e)) }
}
async function clubPick(i: Item, tracks?: Tracks | null, delay = 0) {
  const c = club!, media = await mediaOf(i)
  const go = (start: boolean) => { c.next = null; c.media = media; c.item = i; c.tracks = tracks ?? null; c.at = 0; if (start) clubAct("start", {}); else c.party.setMedia(media, i, 0, false) }
  clearTimeout(c.next?.timer)
  if (!delay) return go(false)
  c.next = {title: titleOf(i), at: performance.now() + delay * 1000, timer: setTimeout(() => { if (c === club) go(true) }, delay * 1000)}
  heardClub()
}

// ---------- before it starts
async function shareCode() {
  const url = "https://mizly.org/join#" + club!.lib.formatCode(club!.room.me.room)   // that page opens the app, or shows the code to who doesn't have it
  if (navigator.share) return navigator.share({url}).catch(() => {})
  try { await navigator.clipboard.writeText(url); toast("Link copied. Send it to your friends") } catch { toast("The link is " + url) }
}
function clubLobby() {
  const c = club!, {room: r, isHost, choice, mismatch, match, media} = c.party.state, i = choice?.ref ?? mismatch?.candidate.ref, host = r!.participants.find(p => p.host)?.name ?? "the host", mine = c.party.state.peerId
  const guests = r!.participants.filter(p => !p.host), able = guests.filter(p => p.match?.state === "matched").length
  const key = JSON.stringify([i && keyOf(i), media?.title, match, isHost, r!.control, r!.participants.map(p => [p.peerId, p.name, p.host, p.match])])
  if (c.room.drawn === key && main.querySelector(".lobby")) return
  c.room.drawn = key; frame(false)
  const apart = Math.round(Math.abs(mismatch?.deltaMs ?? 0) / 1000), says = isHost ? !media || !c.item ? "Choose something to watch." : guests.length ? `${able} of ${guests.length} ${guests.length === 1 ? "guest has" : "guests have"} it.` : "Send the link to your friends, then start when everyone is here. They can also type this code."
    : !media ? `Waiting for ${host} to choose something.` : mismatch ? `Your version is ${apart < 90 ? plural(apart, "second", "seconds") : plural(Math.round(apart / 60), "minute", "minutes")} ${mismatch.deltaMs > 0 ? "longer" : "shorter"}, so scenes may not line up.`
    : match?.state === "unavailable" ? "It isn't on any of your servers, so it can't play here." : choice ? `Starts when ${host} presses Start.` : "Checking your servers…"
  const art = i && el("img", {className: "scene", alt: "", src: picture(i.server, i.kind === "episode" ? i.poster : i.id, "wide")})
  if (art) { art.onload = () => tint(art); art.onerror = () => art.remove() }
  const has = {matched: "Has this title", mismatched: "Has another version", unavailable: "Doesn't have this title", searching: "Checking…"}
  show(el("section", {className: "hero lobby"}, ...(art ? [art] : []), el("div", {className: "words"}, el("h1", {}, i ? titleOf(i) : media ? media.series ? `${media.series.title}: ${media.title}` : media.title : "Watch together"),
    el("p", {className: "about"}, says), el("p", {className: "code"}, c.lib.formatCode(r!.code)),
    el("div", {className: "acts"}, ...(isHost && c.item ? [el("button", {className: "main", onclick: () => act("start")}, icon("play"), "Start")] : mismatch ? [el("button", {className: "main", onclick: () => { c.fine.add(mismatch.candidate.id); c.party.acceptMismatch() }}, "Use my version")] : []),
      el("button", {onclick: shareCode}, icon("link"), "share" in navigator ? "Share link" : "Copy link"), ...(isHost ? [el("a", {className: "plain", href: "#/"}, c.item ? "Choose something else" : "Choose something")] : []), el("button", {onclick: () => { void shutClub(); location.hash = "#/" }}, "Leave")))),
    el("section", {className: "crowd"}, el("h2", {}, r!.participants.length === 1 ? "Just you so far" : `${r!.participants.length} here`), group(...r!.participants.map(p => line({lead: avatar(p.name), title: p.peerId === mine ? `${p.name} (you)` : p.name,
      sub: [p.host ? "Host" : media ? has[p.match?.deltaMs && p.match.state === "searching" ? "mismatched" : p.match?.state ?? "searching"] : "", /^Mizly\//.test(p.client) ? "" : p.client.split("/")[0]].filter(Boolean).join(", ")})),
      ...(isHost ? [option("Everyone can control playback", "Off: only you can play, pause and skip", el("input", {type: "checkbox", role: "switch", checked: r!.control === "everyone", onchange: e => act("everyone", {on: e.target.checked})}))] : []))))
}
