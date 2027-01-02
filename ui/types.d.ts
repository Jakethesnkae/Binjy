// What the server sends, and the parts of the two bundled libraries that are used. The files here are plain scripts that share one scope.

type Kind = "movie" | "show" | "episode"
type ServerType = "plex" | "jellyfin" | "emby" | "silo"
type Card = {id: string, kind: Kind, title: string, sub: string, code: string, percent: number, seen?: boolean, poster: string, library?: string, order?: string, sharp?: string, sound?: string, server: string, serverName: string,
  ids?: string[], also?: {server: string, id: string, serverName: string}[]}   // also: the other servers that have it
type Track = {id: string, lang: string, label: string, default: boolean, also?: boolean}   // also: subtitles that can show as a second language
type Episode = {id: string, season: number | null, episode: number | null, title: string, seasonId?: string, seen?: boolean, percent?: number}
type Item = Card & {overview: string, resume: number, length: number, rated: string, episodes: Episode[], audio: Track[], subs: Track[], year: number, rating?: number, people?: {name: string, role: string, picture?: string, id?: string}[],
  file?: {container: string, video: string, range: string, width: number, height: number, kbps: number, size: number},
  chapters: {title: string, at: number}[], versions?: {id: string, name?: string, width: number, height: number, kbps: number}[], version?: string, marks: {kind: "recap" | "intro" | "credits", from: number, to: number}[],
  scores?: {from: string, value: string}[], genres?: string[], by?: string[], wrote?: string[], tagline?: string, trailer?: {id?: string, url?: string}}
type Library = {id: string, title: string, kind: "movie" | "show", server: string, serverName: string}
type Shelf = {title: string, serverName: string, items: Card[]}
type Problem = {server: string, error: string, expired?: ServerType, at?: string, type?: ServerType}
type Home = {libraries: Library[], rows: Shelf[], errors: Problem[], servers: number}
type Watching = Card & {user: string, device: string, paused: boolean}

type Prefs = {theme?: string, poster?: number, posterTV?: number, posterPhone?: number, textTV?: number, textPhone?: number, color?: boolean, featured?: boolean, quality?: number, audio?: string, subs?: string, order?: string[], hidden?: string[], servers?: string[], off?: string[],
  start?: string, keys?: Record<string, string>, arrows?: boolean, stats?: boolean, statsHide?: boolean, skipIntro?: boolean, debug?: boolean, updates?: boolean, groups?: {name: string, ids: string[]}[], wordSize?: number, wordColor?: string, night?: boolean, trailers?: boolean, saver?: boolean, lang?: string, warm?: string, warmth?: number,
  back?: number, ahead?: number, rewind?: number, nextIn?: number, skipCredits?: boolean, stillThere?: boolean, spoilers?: boolean, sleep?: number, keepSpeed?: boolean, speed?: number, style?: string, welcomed?: boolean,
  nav?: string, navLook?: string, navNames?: boolean, navOff?: string[], surprise?: boolean, rows?: string, hero?: boolean, again?: number, pauseText?: boolean, wheel?: string, names?: boolean, sideways?: boolean, labels?: boolean, searchTab?: boolean, scene?: string, text?: number, motion?: string, side?: string, navOrder?: string[], rowOrder?: string[], rowsOff?: string[]}   // nextIn: seconds until the next episode, -1 for never; sleep: minutes
type User = {id: string, name: string, email: string, role: string, joined?: string, seen?: string | null, servers?: number, kinds?: string | null, local?: boolean, kids?: number}   // kids: up to which age, in a child's profile
// Hours count from 1970. plays: by how it plays ("how original") by screen ("on tv") and by kind of server ("from plex"). straight: about how many bytes didn't come through Mizly ("direct plex", "home plex").
type Hour = {at: number, peak: number, carried: number, plays: Record<string, number>, straight: Record<string, number>}
type Machine = {cores: number, load?: number, memory?: number, free?: number, disk?: number, left?: number}
type Overview = {watching: number, rooms: number, flow: number, straight: number, most: number, since: number, version: string, hours: Hour[], machine: Machine}
type Invited = {id: string, note: string}
type Team = {people: User[], invites: Invited[]}
type Server = {id: string, type: ServerType, name: string, url: string, account: string, mine: boolean, open: boolean, shared: string[]}
type SignIns = {google?: boolean, open?: boolean, setup?: false | "open" | "closed"}
type Settings = {open: boolean, address?: string, fixed?: boolean, services?: Record<string, string>, google?: {id: string} | null, mail?: {host: string, port: number, username: string, from: string} | null}

type Tracks = {audio: string | null, sub: string | null, file?: string}   // file: one of several of the same title
type Source = Partial<Tracks> & {server?: string, id?: string, room?: string, small?: boolean, extra?: boolean, second?: string | null}   // extra: a trailer; second: subtitles of another language above
type Play = {play: string, way?: "direct" | "home" | "", url: string, direct?: string, base?: string, plex?: {timeline: string, ask?: string, ping?: string, stop?: string}, here?: boolean, told?: boolean, allowed?: Promise<boolean>, left?: "low" | "full", home?: {type: ServerType, id: string, tried: string[], at: string}, found?: Promise<string>, hls: boolean, how: string, why?: string, cant?: string, subs: boolean, pick?: {audio: number, sub: number}, broken?: (text: string, why?: {route?: boolean}) => void}

type Person = {name: string, host: boolean, ready: boolean, you: boolean}
type RoomView = {talk?: Said[], wishes?: Hoped[], now: number, step: number, take: number, started: boolean, playing: boolean, waiting: boolean, pos: number, at: number, title: string, poster: string,
  people: Person[], missing: string[], host: boolean, everyone: boolean, key?: string, next?: {title: string, at: number} | null}   // key: for who became the host because the last one left
type Room = {me: {room: string, member: string, name: string, host: string}, is: RoomView | null, take: number, stop: AbortController, beat?: number, tick?: number, soon?: number,
  jumped?: number, told?: number, leapt?: number, going?: boolean, refused?: boolean, names?: string, drawn?: string, club?: boolean}   // club: one with a code, kept by party.js
type Hosting = {room: string, host: string, name?: string, server?: string, id?: string, show?: string | null, club?: boolean}

interface Window { ManagedMediaSource?: typeof MediaSource, Hls?: typeof Hls }
interface HTMLVideoElement { webkitEnterFullscreen?(): void }
declare class Hls {
  static isSupported(): boolean
  static Events: {ERROR: string}
  static ErrorTypes: {MEDIA_ERROR: string, NETWORK_ERROR: string}
  static ErrorDetails: {MANIFEST_INCOMPATIBLE_CODECS_ERROR: string, BUFFER_ADD_CODEC_ERROR: string}
  constructor(options: Record<string, unknown>)
  on(event: string, heard: (event: string, data: {fatal: boolean, type: string, details: string}) => void): void
  loadSource(url: string): void
  attachMedia(video: HTMLVideoElement): void
  recoverMediaError(): void
  startLoad(): void
  destroy(): void
}
type Pen = {timeOffset: number, ready: Promise<unknown>, renderer: {setTrack(text: string): unknown}, destroy(): unknown}
type PenKind = new (options: Record<string, unknown>) => Pen
