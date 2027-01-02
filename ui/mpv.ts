// The Windows app brings a player of its own, mpv, which shows the untouched file: 4K HEVC, HDR, and Dolby or DTS sound as it is.
// The Android app brings Google's ExoPlayer, which uses the device's own video chip for the same. What it can't play, the page still does.
// The iPhone app does the same with AetherEngine, and speaks the same language as Android's.
// They all draw behind this page. Here they take the place of the browser's video, so everything else works without knowing.
type Loading = {url: string, start: number, pick?: {audio: number, sub: number}, subs?: string}
type AppNews = {version: string, state: "same" | "looking" | "loading" | "ready" | "failed", next?: string, percent?: number}
type Heard = {name: "update", data: AppNews} | {name: "glimpse", data: string} | {name: "bars", data: number} | {name: "loaded"} | {name: "ready"} | {name: "failed", data?: string} | {name: "gone"} | {name: "time-pos" | "duration" | "demuxer-cache-time" | "frame-drop-count" | "estimated-vf-fps" | "container-fps" | "screen-hz", data: number | null}
  | {name: "eof-reached" | "paused-for-cache" | "pause", data: boolean | null} | {name: "hwdec-current" | "audio-codec-name", data: string | null}
  | {name: "video-params", data: {w?: number, h?: number, gamma?: string, colormatrix?: string} | null} | {name: "video-target-params", data: {gamma?: string} | null} | {name: "audio-out-params", data: {format?: string, "channel-count"?: number} | null}
type OwnPlayer = {load(o: Loading): void, stop(): void, set(name: "pause" | "speed" | "volume" | "mute" | "time" | "zoom" | "glimpse" | "sub-size" | "sub-color" | "night" | "sub-delay" | "audio-delay" | "rate", value: number | boolean): void, on(tell: (h: Heard) => void): void,
  zoom?: boolean, night?: boolean, late?: boolean, rate?: boolean, corner?(at: [number, number, number, number] | null): void, settings?: {list?: OwnSetting[], update?: AppNews}, update?(what: "look" | "install"): void, conf?(): void, discord?(o: {id: string, title: string, sub: string, start: number, end: number} | null): void, near?(): Promise<Near[]>, home?(o: Homely): Promise<string>, who?(address: string): Promise<{id: string, name: string} | null>, carry?(o: Errand): Promise<Fetched>, change?(name: string, value: OwnSetting["value"]): void}   // an older app has none
type Near = {type: ServerType, address: string, id?: string, name?: string}
type Homely = {type: ServerType, id: string, tried: string[], here?: boolean}   // here: this device shares its internet connection with the server
type Errand = {key: string, type?: ServerType, id: string, tried: string[], method: string, path: string, headers: Record<string, string>, body: string}   // what Mizly asks of a server that only answers at home
type Fetched = {status: number, type?: string, location?: string, range?: string, data?: Uint8Array<ArrayBuffer> | string}   // status 0: no such server here; text is base64
type OwnSetting = {name: string, group: string, title: string, sub: string, value: boolean | number | string, choices?: [boolean | number | string, string][], range?: [number, number], unit?: string}
const EXO = / MizlyApp\/\S+\+exo/.test(navigator.userAgent)
const OWN = EXO ? exoPlayer() : (window as {mizlyPlayer?: OwnPlayer}).mizlyPlayer
function exoPlayer(): OwnPlayer {
  const {ReactNativeWebView: app} = window as unknown as {ReactNativeWebView: {postMessage(what: string): void}}, say = (o: object) => app.postMessage("own?" + JSON.stringify(o))
  let heard = (_: Near[]) => {}
  const waits = new Map<number, (got: any) => void>()
  let asks = 0
  const ask = <T>(what: string, o: object, none: T) => new Promise<T>(ok => { const n = ++asks, done = (got: T) => { waits.delete(n); ok(got) }; waits.set(n, done); say({...o, do: what, ask: n}); setTimeout(done, 30000, none) })
  return {zoom: /\+zoom/.test(navigator.userAgent), night: /\+night/.test(navigator.userAgent), late: /\+late/.test(navigator.userAgent), rate: /\+rate/.test(navigator.userAgent), ...(/\+home/.test(navigator.userAgent) && {home: (o: object) => ask("home", o, ""), who: (address: string) => ask("who", {address}, null), carry: (o: object) => ask<Fetched>("carry", o, {status: 0})}), near: () => new Promise(ok => { heard = ok; say({do: "near"}); setTimeout(ok, 6000, []) }), load: o => say({do: "load", ...o}), stop: () => say({do: "stop"}), set: (name, value) => say({do: "set", name, value: +value}), on: tell => { const hear = (h: Heard | {name: "near", data: Near[]} | {name: "answer", data: {ask: number, got: unknown}}) => h.name === "near" ? heard(h.data) : h.name === "answer" ? waits.get(h.data.ask)?.(h.data.got) : tell(h); Object.assign(window, {mizlyHear: hear}) }}
}

/** The player's own settings, as the app lists them. They belong to this computer, not to the account. */
const ownList = (OWN?.settings?.list ?? []).map(s => ({...s}))
function ownSettings() {
  const set = (s: OwnSetting, value: OwnSetting["value"]) => OWN!.change?.(s.name, s.value = value)
  const control = (s: OwnSetting) => {
    if (typeof s.value === "boolean") return el("input", {type: "checkbox", role: "switch", checked: s.value, onchange: e => set(s, e.target.checked)})
    if (s.choices) return el("select", {className: "set", onchange: e => set(s, e.target.value)}, ...s.choices.map(([v, text]) => el("option", {value: String(v), selected: v === s.value}, text)))
    if (typeof s.value === "string") return el("input", {type: "color", className: "set", value: s.value, onchange: e => set(s, e.target.value)})
    const [min, max] = s.range ?? [0, 100], says = () => `${s.value}${s.unit ? (s.unit === "%" ? "" : " ") + s.unit : ""}`, shown = el("output", {}, says())
    return el("div", {className: "slide"}, el("input", {type: "range", min, max, value: s.value, oninput: e => { set(s, +e.target.value); shown.textContent = says() }}), shown)
  }
  return [...[...new Set(ownList.map(s => s.group))].flatMap(g => [el("h2", {}, g), group(...ownList.filter(s => s.group === g).map(s => option(s.title, s.sub, control(s))))]),
    ...(OWN?.conf ? [el("h2", {}, "Advanced"), group(line({lead: pic("log"), title: "Your own mpv.conf", sub: "Opens your own player config. It overrides the settings above, starting with the next title", onclick: () => OWN.conf!()}))] : [])]
}

/** The app's own version, and its button to get a newer one. */
let appNews = OWN?.settings?.update
function appLine() {
  const n = appNews
  if (!n) return []
  const says = {same: "You're up to date", looking: "Checking for updates…", loading: `Getting version ${n.next}… ${n.percent ?? 0}%`, ready: `Version ${n.next} is ready. It also installs when you close Mizly`, failed: "Couldn't check for updates. Mizly will try again later"}
  const row = group(line({lead: pic("again"), title: n.state === "ready" ? "Restart to update" : `Mizly for Windows ${n.version}`, sub: says[n.state], onclick: n.state === "ready" ? () => OWN!.update?.("install") : n.state === "same" || n.state === "failed" ? () => OWN!.update?.("look") : null}))
  row.id = "app"
  return [row]
}

/** Tells the phone apps' own players how subtitles look. The computer apps have more settings for it themselves. */
const dressWords = () => { if (/\+words/.test(navigator.userAgent)) { OWN!.set("sub-size", prefs.wordSize ?? 100); OWN!.set("sub-color", parseInt((prefs.wordColor ?? "#ffffff").slice(1), 16)) } }

/** What the performance overlay says about it. Older apps don't tell everything, and what's missing is left out. */
type Stats = [string, [string, string | number | false | null | undefined][]][]
let aboutOwn = (): Stats => []
/** Whether the height of Atmos or DTS:X is heard, as far as the player can know. FFmpeg, in mpv too, decodes only the channels below it. */
function heights(name = "", codec = "", out: {format?: string, "channel-count"?: number} = {}, decoder = "") {
  if (!/atmos|dts[:-]?x\b/i.test(name) && !/joc/i.test(codec) || !out.format) return ""
  const many = out["channel-count"] ?? 0
  return /^spdif/.test(out.format) ? "Sent to the receiver" : many > 8 ? "Used" : /dolby|joc/i.test(decoder) ? "Up to this device's Dolby decoder" : `Not used, plays as ${({8: "7.1", 6: "5.1", 2: "stereo"} as Record<number, string>)[many] ?? "the other channels"}`
}
if (OWN) {
  const s = {src: "", time: 0, at: 0, length: NaN, paused: true, ready: 0, seeking: false, ended: false, error: null as {code: number, message?: string} | null, loaded: 0, rate: 1, usual: 1, volume: video.volume, muted: video.muted}
  const info: Record<string, any> = {}, say = (...names: string[]) => { for (const n of names) video.dispatchEvent(new Event(n)) }
  // It tells the time a few times a second. In between it runs on, so rooms stay in step.
  const now = () => s.ready >= 3 && !s.paused && !s.seeking && !s.ended ? Math.min(s.length || Infinity, s.time + Math.min(1, (performance.now() - s.at) / 1000) * s.rate) : s.time
  const props: PropertyDescriptorMap & ThisType<HTMLVideoElement> = {
    currentTime: {get: now, set(to: number) { if (!s.ready) return; s.time = Math.max(0, to); s.at = performance.now(); s.seeking = true; s.ended = false; OWN.set("time", s.time); say("seeking", "timeupdate") }},
    duration: {get: () => s.length}, paused: {get: () => s.paused}, ended: {get: () => s.ended}, seeking: {get: () => s.seeking}, readyState: {get: () => s.ready}, error: {get: () => s.error},
    videoWidth: {get: () => info["video-params"]?.w ?? 0}, videoHeight: {get: () => info["video-params"]?.h ?? 0},
    buffered: {get: () => ({length: s.ready ? 1 : 0, start: () => Math.min(s.time, now()), end: () => Math.max(s.loaded, now())})},
    playbackRate: {get: () => s.rate, set(to: number) { if (to === s.rate) return; s.time = now(); s.at = performance.now(); s.rate = to; OWN.set("speed", to); say("ratechange") }},
    defaultPlaybackRate: {get: () => s.usual, set(to: number) { s.usual = to }},
    volume: {get: () => s.volume, set(to: number) { s.volume = Math.max(0, Math.min(1, to)); OWN.set("volume", s.volume); say("volumechange") }},
    muted: {get: () => s.muted, set(to: boolean) { s.muted = to; OWN.set("mute", to); say("volumechange") }},
    // At the end it starts over, also after a skip to that end, which the player doesn't tell a second time.
    play: {value() { if (EXO && document.hidden) return Promise.reject(new DOMException("The app is in the background", "AbortError")); if (!s.src) return Promise.reject(new DOMException("Nothing to play", "NotSupportedError")); if (s.ended || info["eof-reached"] && s.time > s.length - .5) this.currentTime = 0; if (s.paused) { s.at = performance.now(); s.paused = false; OWN.set("pause", false); say("play"); if (s.ready >= 3) say("playing") } return Promise.resolve() }},
    pause: {value() { if (s.paused) return; s.time = now(); s.paused = true; OWN.set("pause", true); say("pause") }},
    // The page lets go of a video by emptying it.
    load: {value() { if (s.src) OWN.stop(); Object.assign(s, {src: "", time: 0, length: NaN, paused: true, ready: 0, seeking: false, ended: false, error: null, loaded: 0}); say("emptied") }},
    getVideoPlaybackQuality: {value: () => null},
    // The page draws subtitles that are files of their own. They follow the clock, because no picture passes through here.
    requestVideoFrameCallback: {value(tell: VideoFrameRequestCallback) {
      const id = ++frames, look = () => {
        if (id !== frames) return
        if (s.ready < 2 || now() === drawn) return void setTimeout(look, 40)
        drawn = now(); tell(performance.now(), {mediaTime: drawn, width: this.videoWidth, height: this.videoHeight, expectedDisplayTime: performance.now(), presentationTime: performance.now(), presentedFrames: id})
      }
      setTimeout(look, 40)
      return id
    }},
    cancelVideoFrameCallback: {value() { frames++ }},
  }
  let frames = 0, drawn = -1
  for (const p of Object.values(props)) p.configurable = true
  useOwn = on => {
    if (on === own) return
    own = on; drawn = -1
    if (on) {
      s.volume = video.volume; s.muted = video.muted; s.usual = video.defaultPlaybackRate
      Object.defineProperties(video, props); document.documentElement.dataset.own = ""
      OWN.set("volume", s.volume); OWN.set("mute", s.muted)
    } else {
      for (const name in props) delete (video as unknown as Record<string, unknown>)[name]
      delete document.documentElement.dataset.own
      Object.assign(video, {volume: s.volume, muted: s.muted, defaultPlaybackRate: s.usual})
    }
  }
  useOwn(true)
  if (EXO) {   // full screen the browser's way would put a black page of its own over the film
    let full = false
    const go = async (on: boolean) => { if (full !== on) { full = on; document.dispatchEvent(new Event("fullscreenchange")) } }
    Object.defineProperty(document, "fullscreenElement", {get: () => full ? box : null})
    box.requestFullscreen = () => go(true); document.exitFullscreen = () => go(false)
  }
  playOwn = o => {
    Object.assign(s, {src: o.url, time: o.start, at: performance.now(), length: NaN, ready: 0, seeking: false, ended: false, error: null, loaded: 0, rate: s.usual})
    dressWords(); tellLate(); if (OWN.rate) OWN.set("rate", store.get("rate") === "on"); if (OWN.night) OWN.set("night", !!prefs.night); OWN.set("speed", s.rate); OWN.set("pause", s.paused); OWN.load(o); say("loadstart")
  }
  OWN.on(h => {
    if (h.name === "update") {
      if (h.data.state === "ready" && appNews?.state !== "ready" && !document.body.classList.contains("watching")) toast(`Mizly ${h.data.next} is ready. It installs when you close the app.`)
      appNews = h.data
      return document.getElementById("app")?.replaceWith(...appLine())
    }
    if (h.name === "gone" || h.name === "failed") { if (s.src) { s.error = {code: h.name === "failed" && h.data?.startsWith("network") ? 2 : 4, message: h.name === "failed" ? h.data : ""}; s.ready = 0; say("error") } return }
    if (!s.src) return
    if (h.name === "pause") {   // another app took the sound, or someone pressed the button of the small window
      if (h.data !== false && !s.paused) { s.time = now(); s.paused = true; say("pause") }
      if (h.data === false && s.paused) { s.at = performance.now(); s.paused = false; say("play"); if (s.ready >= 3) say("playing") }
      return
    }
    if (h.name === "loaded") { s.ready = Math.max(s.ready, 1); return say("durationchange", "loadedmetadata") }
    if (h.name === "ready") {   // the picture for this moment is there, at the start or after a skip
      const skipped = s.seeking
      s.ready = 4; s.seeking = false; s.at = performance.now(); say("canplay")
      if (skipped) say("seeked")
      return s.paused ? undefined : say("playing")
    }
    if (h.name === "glimpse") return glimpsed(Uint8Array.from(atob(h.data), c => c.charCodeAt(0)))
    if (h.name === "bars") { visible = h.data; seen = [visible, visible, visible]; return fit() }
    info[h.name] = h.data
    if (h.name === "time-pos" && h.data !== null && !s.seeking) { s.time = h.data; s.at = performance.now(); say("timeupdate") }
    if (h.name === "duration" && h.data) { s.length = h.data; if (s.ready) say("durationchange") }
    if (h.name === "demuxer-cache-time") s.loaded = h.data ?? 0
    if (h.name === "paused-for-cache" && s.ready >= 2) { s.time = now(); s.at = performance.now(); s.ready = h.data ? 2 : 4; if (!s.paused) say(...(h.data ? ["waiting"] : ["canplay", "playing"])) }
    if (h.name === "eof-reached" && h.data && !s.ended) { s.time = s.length || s.time; s.ended = s.paused = true; OWN.set("pause", true); say("timeupdate", "pause", "ended") }
  })
  aboutOwn = () => {
    const picture = info["video-params"] ?? {}, sound = info["audio-params"] ?? {}, out = info["audio-out-params"] ?? {}, dolby = info["current-tracks/video/dolby-vision-profile"]
    const hdr = (g?: string) => g === "pq" || g === "hlg", fps = info["container-fps"], decoder = info["hwdec-current"], pass = /^spdif/.test(out.format ?? ""), screen = info["screen-hz"] ?? info["display-fps"]
    const rate = (bits?: number) => bits ? bits >= 1e6 ? `${(bits / 1e6).toFixed(1)} Mbps` : `${Math.round(bits / 1e3)} kbps` : "", nits = (n?: number) => n ? `${n < 1 ? n.toFixed(4) : Math.round(n)} nits` : ""
    const plain = (codec?: string) => codec?.replace(/^mp4a.*/, "aac").replace(/^(vnd\.|x-)/, "").toUpperCase()
    return [
      ["Video", [["Codec", plain(info["video-codec"]?.split(" ")[0])], ["Resolution", picture.w && `${picture.w} × ${picture.h}`], ["FPS", fps && +fps.toFixed(3)], ["Bitrate", rate(info["video-bitrate"])],
        ["Decoder", EXO ? decoder : decoder && decoder !== "no" ? `Graphics card (${decoder})` : "Processor"], ["Dolby Vision", dolby ? `Profile ${dolby}` : picture.colormatrix === "dolbyvision" && "Yes"]]],
      ["Audio", [["Codec", plain(info["audio-codec-name"])], ["Sample rate", sound.samplerate && `${sound.samplerate / 1000} kHz`], ["Channels", sound["hr-channels"] ?? sound["channel-count"] ?? out["channel-count"]], ["Bitrate", rate(info["audio-bitrate"])],
        ["Decoder", info["audio-decoder"]], ["Night mode", info.night && "On"], ["Height channels", heights(heardNow()?.label, info["audio-codec-name"], out, info["audio-decoder"])], ["Passthrough", out.format && (pass ? "Yes" : "No")]]],
      ["Color", [["Pixel format", picture["hw-pixelformat"] ?? picture.pixelformat], ["Matrix", picture.colormatrix], ["Primaries", picture.primaries], ["Transfer", picture.gamma],
        ["Shown as", hdr(picture.gamma) && (hdr(info["video-target-params"]?.gamma) ? "HDR" : "Tone mapped to SDR")]]],
      ["HDR", hdr(picture.gamma) ? [["Max luma", nits(picture["max-luma"])], ["Min luma", nits(picture["min-luma"])], ["MaxCLL", nits(picture["max-cll"])], ["MaxFALL", nits(picture["max-fall"])]] : []],
      ["Performance", [["Render FPS", info["estimated-vf-fps"]?.toFixed(2)], ["Screen", screen && `${Math.round(screen)} Hz`], ["A/V sync", typeof info.avsync === "number" && `${(info.avsync * 1000).toFixed(0)} ms`],
        ["Dropped", `${(info["frame-drop-count"] ?? 0) + (info["decoder-frame-drop-count"] ?? 0)}`]]],
      ["Buffer", [["Ahead", `${Math.max(0, s.loaded - now()).toFixed(0)} s`], ["Speed", rate((info["cache-speed"] ?? 0) * 8)]]],
      ["App", [["Player", EXO ? / iOS$/.test(navigator.userAgent) ? "AetherEngine" : "ExoPlayer" : "mpv"]]],
    ]
  }
}
