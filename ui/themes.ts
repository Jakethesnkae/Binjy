// Themes: a dark ground and one color for what stands out. New ones come with new pages, and anyone can make and share their own.
type Theme = {name: string, ground: string, main: string, sky?: [string, string]}   // sky: two lights behind the page, in opposite corners
const THEMES: Record<string, Theme> = {
  charcoal: {name: "Charcoal", ground: "#101012", main: "#ffffff"}, black: {name: "Black", ground: "#000000", main: "#ffffff"}, midnight: {name: "Midnight", ground: "#0b1020", main: "#ffffff"},
  harbor: {name: "Harbor", ground: "#0b1720", main: "#7cc7ff"}, forest: {name: "Forest", ground: "#0d1711", main: "#8fdc9f"}, ember: {name: "Ember", ground: "#17100d", main: "#ff9a5c"}, plum: {name: "Plum", ground: "#170f1b", main: "#dba2ff"},
  rose: {name: "Rose", ground: "#1a0f13", main: "#ff9db4"}, gold: {name: "Gold", ground: "#15120b", main: "#f2cb6c"}, lagoon: {name: "Lagoon", ground: "#071716", main: "#62e0cf"}, slate: {name: "Slate", ground: "#14181d", main: "#b8c7d9"},
  coffee: {name: "Coffee", ground: "#18130f", main: "#dcb894"}, grape: {name: "Grape", ground: "#0f0d1f", main: "#a7a1ff"}, cherry: {name: "Cherry", ground: "#170a0a", main: "#ff7070"}, lime: {name: "Lime", ground: "#10140a", main: "#cdf06a"}, neon: {name: "Neon", ground: "#0a0a12", main: "#ff6ad5"},
  aurora: {name: "Aurora", ground: "#071318", main: "#7ef0c0", sky: ["#0d6c5a", "#46349c"]}, sunset: {name: "Sunset", ground: "#170d16", main: "#ffb27a", sky: ["#a8481f", "#8a2358"]}, reef: {name: "Reef", ground: "#06121f", main: "#7fd0ff", sky: ["#0d5596", "#0c7d72"]},
  galaxy: {name: "Galaxy", ground: "#0b0a1a", main: "#c3a6ff", sky: ["#4d249c", "#8c1f70"]}, lava: {name: "Lava", ground: "#140a08", main: "#ff8f63", sky: ["#98210f", "#8a5208"]}, candy: {name: "Candy", ground: "#150d1a", main: "#ff9ee0", sky: ["#96307f", "#2c52a8"]},
  meadow: {name: "Meadow", ground: "#0b140d", main: "#c6f07a", sky: ["#2f6f2a", "#6b6612"]}, dusk: {name: "Dusk", ground: "#0e1018", main: "#ffc9a8", sky: ["#36508f", "#874358"]}, arctic: {name: "Arctic", ground: "#0b141b", main: "#d4f1ff", sky: ["#2f6683", "#4f5fa0"]},
  city: {name: "City lights", ground: "#0a0a14", main: "#5cf2ff", sky: ["#0c728f", "#96207a"]},
}
const OWN_THEME = /^#[0-9a-f]{6},#[0-9a-f]{6}$/
const light = (c: string) => { const [r, g, b] = [1, 3, 5].map(n => { const v = parseInt(c.slice(n, n + 2), 16) / 255; return v <= .04 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4 }); return .2126 * r + .7152 * g + .0722 * b }
const mixed = (a: string, b: string, share: number) => "#" + [1, 3, 5].map(n => Math.round(parseInt(a.slice(n, n + 2), 16) * (1 - share) + parseInt(b.slice(n, n + 2), 16) * share).toString(16).padStart(2, "0")).join("")
/** All words are white, so the ground stays dark, and what stands out stays bright enough to stand out. */
function readable(t: Theme): Theme {
  let {ground, main} = t
  while (light(ground) > .035) ground = mixed(ground, "#000000", .15)
  while (light(main) < .22) main = mixed(main, "#ffffff", .15)
  return {...t, ground, main}
}
function themeOf(id?: string): Theme | undefined {
  if (id && Object.hasOwn(THEMES, id)) return THEMES[id]
  if (id && OWN_THEME.test(id)) { const [ground, main] = id.split(","); return readable({name: "Custom", ground, main}) }
}
const skyOf = ({sky: [a, b]}: {sky: [string, string]}) => `radial-gradient(75% 65% at 100% 0%,${a}8c,transparent),radial-gradient(70% 60% at 0% 100%,${b}80,transparent)`
function wearTheme(id?: string) {
  const {ground, main, sky} = themeOf(id) ?? THEMES.charcoal, s = document.documentElement.style
  sky ? document.documentElement.dataset.sky = "" : delete document.documentElement.dataset.sky
  s.setProperty("--sky", sky ? skyOf({sky}) : "none")
  s.setProperty("--ground", ground); s.setProperty("--rail", mixed(ground, "#000000", .35)); s.setProperty("--main", main); s.setProperty("--on", light(main) > .18 ? "#000" : "#fff")
  document.querySelector<HTMLMetaElement>("meta[name=theme-color]")!.content = ground
}
// ---------- less blue light
const WARM_WHEN: [string, string][] = [["", "Off"], ["evening", "8 PM to 6 AM"], ["on", "Always"]]
const WARMTHS: Record<number, [string, string]> = {1: ["Mild", "#fff0de"], 2: ["Warm", "#ffe3c6"], 3: ["Very warm", "#ffd2a3"]}
function wearWarm() {
  const hour = new Date().getHours(), on = prefs.warm === "on" || prefs.warm === "evening" && (hour >= 20 || hour < 6), root = document.documentElement
  if (on) { root.style.setProperty("--warm", WARMTHS[prefs.warmth ?? 2][1]); root.dataset.warm = "" } else delete root.dataset.warm
}
setInterval(wearWarm, 60000)
function warmOptions() {
  const pick = <T,>(now: T, choices: [T, string][], chose: (value: string) => void) => el("select", {className: "set", onchange: e => chose(e.target.value)}, ...choices.map(([value, text]) => el("option", {value: String(value), selected: value === now}, text)))
  const how = option("Warmth", "", pick(prefs.warmth ?? 2, Object.entries(WARMTHS).map(([value, [text]]): [number, string] => [+value, text]), v => setPref("warmth", +v)))
  how.hidden = !prefs.warm
  return [option("Blue light filter", OWN ? "Warmer colors in the evening. Video in this app isn't changed" : "Warmer colors in the evening, also over video", pick<string>(prefs.warm ?? "", WARM_WHEN, v => { setPref("warm", v); how.hidden = !v })), how]
}
// ---------- styles
const STYLES: Record<string, string> = {soft: "Soft", sharp: "Sharp", bubble: "Bubble", glass: "Glass", lines: "Lines"}
const wearStyle = () => { const s = prefs.style; s && s !== "soft" && Object.hasOwn(STYLES, s) ? document.documentElement.dataset.style = s : delete document.documentElement.dataset.style }
function styleList() {
  const list = el("div", {className: "styles"}), draw = () => list.replaceChildren(...Object.entries(STYLES).map(([id, name]) => { const b = el("button", {type: "button", ariaPressed: String((prefs.style ?? "soft") === id), onclick: () => { setPref("style", id); draw(); list.querySelector<HTMLElement>("[aria-pressed=true]")?.focus() }}, el("i", {ariaHidden: "true"}), name); b.dataset.is = id; return b }))
  draw()
  return list
}
function themeList() {
  const list = el("div", {className: "themes"}), draw = () => list.replaceChildren(...Object.entries(THEMES).map(([id, t]) => el("button", {type: "button", ariaPressed: String((themeOf(prefs.theme) ? prefs.theme : "charcoal") === id), onclick: () => { setPref("theme", id); draw(); list.querySelector<HTMLElement>("[aria-pressed=true]")?.focus({preventScroll: true}) }},
    el("span", {className: "wear", style: `--g:${t.ground};--m:${t.main};--r:${mixed(t.ground, "#000000", .35)};--k:${t.sky ? skyOf({sky: t.sky}) : "none"}`, ariaHidden: "true"}, el("i"), el("i", {}, el("u"), el("u"))), t.name)))
  return {list, draw}
}
SETTINGS.themes = () => {
  const own = OWN_THEME.test(prefs.theme ?? "") ? prefs.theme! : "#12161f,#7cc7ff", [g, m] = own.split(",")
  const {list, draw} = themeList()
  const wear = () => { setPref("theme", ground.value + "," + main_.value); code.input.value = prefs.theme!; draw() }
  const ground = el("input", {type: "color", className: "set", value: g, oninput: wear}), main_ = el("input", {type: "color", className: "set", value: m, oninput: wear})
  const code = field("Theme code", {value: OWN_THEME.test(prefs.theme ?? "") ? prefs.theme : "", placeholder: "#12161f,#7cc7ff", autocapitalize: "none", spellcheck: false, required: false}, "Share this code, or enter one from a friend")
  draw()
  return () => show(bar("Themes", "#/settings/appearance"), el("h2", {}, "Style"), styleList(), el("h2", {}, "Colors"), list, el("h2", {}, "Create your own"), group(option("Background", "Always dark, so text stays readable", ground), option("Accent color", "", main_)),
    form([code], "Use this code", async () => { const c = code.input.value.trim().toLowerCase().replace(/\s/g, ""); if (!OWN_THEME.test(c)) throw Error("A theme code looks like #12161f,#7cc7ff"); setPref("theme", c); [ground.value, main_.value] = c.split(","); draw(); toast("Theme applied") }))
}
applyPrefs()   // the first time, as the last script that it needs is here now
