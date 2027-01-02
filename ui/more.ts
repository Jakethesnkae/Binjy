// The settings beyond looks and servers: starting page, player controls, logs, backup and updates.
const SOURCE = "https://github.com/Mizlytv/Mizly"
const keyName = (k: string) => ({" ": "Space", ArrowLeft: "←", ArrowRight: "→", ArrowUp: "↑", ArrowDown: "↓"} as Record<string, string>)[k] ?? (k.length === 1 ? k.toUpperCase() : k)
const flip = (name: "arrows" | "stats" | "statsHide" | "skipIntro" | "skipCredits" | "stillThere" | "spoilers" | "keepSpeed" | "navNames" | "surprise" | "hero" | "pauseText" | "names" | "sideways" | "labels" | "searchTab" | "debug" | "updates" | "night", usual = false) => el("input", {type: "checkbox", role: "switch", checked: prefs[name] ?? usual, onchange: e => setPref(name, e.target.checked)})

const KEYS = !APP && !matchMedia("(pointer:coarse)").matches   // only on a computer: phones and TVs have no keyboard
const moreSettings = () => [el("h2", {}, KEYS ? "Controls" : "Player"), group(
    ...(KEYS ? [line({lead: pic("keys"), title: "Player controls", sub: "Shortcuts and arrow keys", href: "#/settings/controls"})] : []),
    line({lead: pic("gauge"), title: "Playback stats", sub: "Resolution, bitrate, buffer and more", href: "#/settings/stats"})),
  el("h2", {}, "Advanced"), group(
    line({lead: pic("log"), title: "View logs", sub: "Errors on this device", href: "#/settings/logs"}),
    line({lead: pic("picture"), title: "Clear image cache", sub: "Posters will be loaded again", onclick: () => api("/api/clear", {}).then(() => { forgetHome(); toast("Cleared") }).catch(fail)}),
    line({lead: pic("again"), title: "Reset settings", sub: "Restore all defaults", onclick: () => {
      const box = sheet("Reset settings", el("p", {}, "This resets appearance, playback, library and server order, shortcuts and all other settings. Your servers and watch progress are kept."), sureButton("Reset", "Tap again to reset", () => { usePrefs({}); box.close(); toast("Settings reset"); route() }))
    }})),
  ...(APP ? [] : [el("h2", {}, "Backup"), group(
    line({lead: pic("save"), title: "Export settings", sub: "Save to a file", onclick: () => {
      const a = el("a", {download: "mizly-settings.json", href: URL.createObjectURL(new Blob([JSON.stringify(prefs, null, 2)], {type: "application/json"}))})
      a.click(); setTimeout(() => URL.revokeObjectURL(a.href), 1000)
    }}),
    line({lead: pic("load"), title: "Import settings", sub: "Load from a file", onclick: () => {
      const file = el("input", {type: "file", accept: "application/json,.json"})
      file.onchange = async () => { try { usePrefs(checkPrefs(JSON.parse(await file.files![0].text()))); toast("Settings imported"); route() } catch { toast("That isn't a Mizly settings file") } }
      file.click()
    }}))])]
function usePrefs(next: Prefs) { prefs = next; turned = {...next}; replaces = true; setPref("theme", next.theme) }

/** Takes only settings Mizly knows, of the right kind, from a file that could hold anything. */
function checkPrefs(from: unknown): Prefs {
  const yes = (v: unknown) => typeof v === "boolean", large = (v: any) => v >= 90 && v <= 240, letters = (v: any) => v >= 80 && v <= 130, list = (v: unknown) => Array.isArray(v) && v.length < 200 && v.every(x => typeof x === "string" && x.length < 200)
  const kinds: Record<keyof Prefs, (v: any) => boolean> = {
    theme: v => !!themeOf(v), poster: large, posterTV: large, posterPhone: large, textTV: letters, textPhone: letters, quality: v => QUALITY.some(([q]) => q === v), start: v => STARTS.some(([s]) => s === v),
    color: yes, featured: yes, arrows: yes, stats: yes, statsHide: yes, skipIntro: yes, skipCredits: yes, stillThere: yes, spoilers: yes, keepSpeed: yes, night: yes, trailers: yes, saver: yes, lang: v => v in TONGUES, warm: v => WARM_WHEN.some(([w]) => w === v), warmth: v => v in WARMTHS, style: v => Object.hasOwn(STYLES, v), welcomed: yes, nav: v => v === "side" || v === "top", navLook: v => NAV_LOOKS.some(([l]) => l === v), navNames: yes, navOff: list, surprise: yes, rows: v => v === "wide", hero: yes, debug: yes, updates: yes, audio: v => typeof v === "string" && v.length < 10, subs: v => typeof v === "string" && v.length < 10, order: list, hidden: list, servers: list, off: list,
    back: v => SKIPS.includes(v), ahead: v => SKIPS.includes(v), rewind: v => v >= 0 && v <= 60, again: v => v >= 0 && v <= 60, pauseText: yes, names: yes, sideways: yes, labels: yes, searchTab: yes, side: v => v === "narrow" || v === "open", navOrder: list, rowOrder: list, rowsOff: list, motion: v => MOTIONS.some(([m]) => m === v), scene: v => v === "soft" || v === "none", text: letters, wheel: v => v === "volume" || v === "skip", nextIn: v => v >= -1 && v <= 60, sleep: v => v === 0 || SLEEPS.includes(v), speed: v => v >= .25 && v <= 4,
    wordSize: v => WORD_SIZES.some(([s]) => s === v), wordColor: v => WORD_COLORS.some(([c]) => c === v),
    groups: v => Array.isArray(v) && v.length < 30 && v.every(g => typeof g?.name === "string" && g.name.length < 50 && list(g.ids)),
    keys: v => typeof v === "object" && Object.entries(v).every(([k, x]) => k in SHORTCUTS && typeof x === "string" && x.length < 20)}
  if (!from || typeof from !== "object" || Array.isArray(from)) throw Error("not settings")
  const good = Object.entries(from).filter(([k, v]) => v != null && Object.hasOwn(kinds, k) && kinds[k as keyof Prefs](v))
  if (!good.length && Object.keys(from).length) throw Error("not settings")
  return Object.fromEntries(good)
}

const STARTS: [string, string][] = [["", "Home"], ["lib", "Libraries"], ["search", "Search"]]
Object.assign(SETTINGS, {
  general: () => () => show(bar("General", "#/settings"), group(
    option("Start page", "Shown when you open Mizly", el("select", {className: "set", onchange: e => setPref("start", e.target.value)}, ...STARTS.map(([value, text]) => el("option", {value, selected: (prefs.start ?? "") === value}, text)))),
    option("Language", "For menus and buttons", el("select", {className: "set", onchange: e => { setPref("lang", e.target.value); setTimeout(() => speak(), 600) }}, ...[["", "Automatic"], ...Object.entries(TONGUES)].map(([value, text]) => el("option", {value, selected: (prefs.lang ?? "") === value}, text)))),
    option("This device's name", "Shown on your other devices", el("input", {className: "set", type: "text", maxLength: 40, value: deviceName(), ariaLabel: "This device's name", onchange: e => renameDevice(e.target.value)})))),
  stats: () => () => show(bar("Playback stats", "#/settings"), group(
    option("Show while watching", "Resolution, frame rate, buffer and source", flip("stats")),
    option("Hide with the controls", "Fades out together with the player controls", flip("statsHide", true)))),
  controls() {
    const list = el("div", {className: "group"})
    const draw = () => list.replaceChildren(...(Object.keys(SHORTCUTS) as Shortcut[]).map(k => {
      const b: HTMLButtonElement = el("button", {type: "button", onclick: () => {
        b.textContent = "Press a key"
        const done = () => { removeEventListener("keydown", take, true); b.onblur = null; draw() }
        const take = (e: KeyboardEvent) => {
          if (["Shift", "Control", "Alt", "Meta"].includes(e.key)) return
          e.preventDefault(); e.stopImmediatePropagation()
          // One key does one thing: whatever had it before gives it up for this one's old key.
          if (e.key !== "Escape" && e.key !== "Tab") {
            const other = (Object.keys(SHORTCUTS) as Shortcut[]).find(x => x !== k && presses(x, e.key))
            setPref("keys", {...prefs.keys, ...(other && {[other]: shortcut(k)}), [k]: e.key})
          }
          done()
        }
        addEventListener("keydown", take, true); b.onblur = done
      }}, keyName(shortcut(k)))
      return el("div", {}, el("span", {}, el("b", {}, SHORTCUTS[k].title)), b)
    }))
    draw()
    return () => show(bar("Player controls", "#/settings"), group(option("Arrow keys move between the buttons", "Instead of skipping. Press Enter to select.", flip("arrows"))),
      el("h2", {}, "Keyboard shortcuts"), list, el("button", {onclick: () => { setPref("keys", {}); draw() }}, "Reset shortcuts"))
  },
  logs: () => () => {
    const text = logs.join("\n")
    show(bar("Logs", "#/settings"), group(option("Detailed logging", "Also logs every request. Turn it on, then repeat what went wrong.", flip("debug"))),
      text ? el("pre", {className: "logs"}, text) : el("p", {className: "lead"}, "No errors since you opened Mizly."),
      ...(text ? [el("button", {onclick: async e => { try { await navigator.clipboard.writeText(text); e.target.textContent = "Copied" } catch { getSelection()?.selectAllChildren(document.querySelector(".logs")!) } }}, "Copy")] : []))
  },
  async about() {
    const {version} = await api<{version: string}>("/api/version"), owner = isAdmin() && me!.role === "owner", app = navigator.userAgent.match(/Mizly(?:App|Desktop)\/(\S+)/)?.[1]
    const state = el("small", {}, ""), check = async () => { state.textContent = "Checking…"; const n = await newer(version); state.textContent = n === null ? "Couldn't check right now" : n ? `${plural(n, "change", "changes")} newer than yours. Run sudo mizly-update on your server.` : "You're up to date" }
    return () => show(bar("About", "#/settings"), group(
        el("div", {}, pic("about"), el("span", {}, el("b", {}, "Mizly"), el("small", {}, [version ? "Version " + version.slice(0, 7) : "Custom build", app && `app ${app}`].filter(Boolean).join(", ")))),
        line({lead: pic("link"), title: "Source code", sub: SOURCE.slice(8), href: SOURCE})),
      ...(owner && version ? [el("h2", {}, "Updates"), group(el("button", {type: "button", onclick: check}, pic("again"), el("span", {}, el("b", {}, "Check for updates"), state)),
        option("Check automatically", "Once a day, from GitHub. Only shown to you as the owner.", flip("updates", true)))] : []),
      el("h2", {}, "Made with"), group(...([["hls.js", "Apache-2.0", "https://github.com/video-dev/hls.js"], ["JASSUB", "LGPL-2.1 and others", "https://github.com/ThaUnknown/jassub"], ["Better Auth", "MIT", "https://github.com/better-auth/better-auth"]] as const)
        .map(([title, sub, href]) => line({title, sub, href}))))
  },
})
const aboutLine = () => group(line({lead: pic("about"), title: "About", sub: fresh ? `An update is ready: ${plural(fresh, "change", "changes")}` : "Version, updates and licenses", href: "#/settings/about"}))

/** How many changes GitHub has that this Mizly doesn't, or null when that can't be said. */
const newer = (version: string) => fetch(`https://api.github.com/repos/Mizlytv/Mizly/compare/${version}...main`).then(async r => r.ok ? (await r.json()).ahead_by as number : null).catch(() => null)
let fresh = 0
setTimeout(async () => {
  if (me?.role !== "owner" || alone() || prefs.updates === false || Date.now() - Number(store.get("checked")) < 864e5) return
  const {version} = await api<{version: string}>("/api/version").catch(() => ({version: ""})), n = version ? await newer(version) : null
  if (n === null) return
  store.set("checked", String(Date.now())); fresh = n
  if (n) toast("A newer Mizly is ready. See Settings, About.")
}, 15000)
