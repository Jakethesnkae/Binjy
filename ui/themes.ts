// Themes: a dark ground and one color for what stands out. New ones come with new pages, and anyone can make and share their own.
type Theme = {name: string, ground: string, main: string}
const THEMES: Record<string, Theme> = {
  charcoal: {name: "Charcoal", ground: "#101012", main: "#ffffff"}, black: {name: "Black", ground: "#000000", main: "#ffffff"}, midnight: {name: "Midnight", ground: "#0b1020", main: "#ffffff"},
  harbor: {name: "Harbor", ground: "#0b1720", main: "#7cc7ff"}, forest: {name: "Forest", ground: "#0d1711", main: "#8fdc9f"}, ember: {name: "Ember", ground: "#17100d", main: "#ff9a5c"}, plum: {name: "Plum", ground: "#170f1b", main: "#dba2ff"},
  rose: {name: "Rose", ground: "#1a0f13", main: "#ff9db4"}, gold: {name: "Gold", ground: "#15120b", main: "#f2cb6c"}, lagoon: {name: "Lagoon", ground: "#071716", main: "#62e0cf"}, slate: {name: "Slate", ground: "#14181d", main: "#b8c7d9"},
  coffee: {name: "Coffee", ground: "#18130f", main: "#dcb894"}, grape: {name: "Grape", ground: "#0f0d1f", main: "#a7a1ff"}, cherry: {name: "Cherry", ground: "#170a0a", main: "#ff7070"}, lime: {name: "Lime", ground: "#10140a", main: "#cdf06a"}, neon: {name: "Neon", ground: "#0a0a12", main: "#ff6ad5"},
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
  if (id && OWN_THEME.test(id)) { const [ground, main] = id.split(","); return readable({name: "Your own", ground, main}) }
}
function wearTheme(id?: string) {
  const {ground, main} = themeOf(id) ?? THEMES.charcoal, s = document.documentElement.style
  s.setProperty("--ground", ground); s.setProperty("--rail", mixed(ground, "#000000", .35)); s.setProperty("--main", main); s.setProperty("--on", light(main) > .18 ? "#000" : "#fff")
  document.querySelector<HTMLMetaElement>("meta[name=theme-color]")!.content = ground
}
SETTINGS.themes = () => {
  const own = OWN_THEME.test(prefs.theme ?? "") ? prefs.theme! : "#12161f,#7cc7ff", [g, m] = own.split(",")
  const list = el("div", {className: "themes"}), draw = () => list.replaceChildren(...Object.entries(THEMES).map(([id, t]) => el("button", {type: "button", ariaPressed: String((themeOf(prefs.theme) ? prefs.theme : "charcoal") === id), onclick: () => { setPref("theme", id); draw() }},
    el("span", {className: "wear", style: `--g:${t.ground};--m:${t.main};--r:${mixed(t.ground, "#000000", .35)}`, ariaHidden: "true"}, el("i"), el("i", {}, el("u"), el("u"))), t.name)))
  const wear = () => { setPref("theme", ground.value + "," + main_.value); code.input.value = prefs.theme!; draw() }
  const ground = el("input", {type: "color", className: "set", value: g, oninput: wear}), main_ = el("input", {type: "color", className: "set", value: m, oninput: wear})
  const code = field("Theme code", {value: OWN_THEME.test(prefs.theme ?? "") ? prefs.theme : "", placeholder: "#12161f,#7cc7ff", autocapitalize: "none", spellcheck: false, required: false}, "Send this to a friend, or enter the one they sent you")
  draw()
  return () => show(bar("Themes", "#/settings/appearance"), list, el("h2", {}, "Make your own"), group(option("Background", "Stays dark, because the words are white", ground), option("Buttons and highlights", "", main_)),
    form([code], "Use this code", async () => { const c = code.input.value.trim().toLowerCase().replace(/\s/g, ""); if (!OWN_THEME.test(c)) throw Error("A theme code looks like #12161f,#7cc7ff"); setPref("theme", c); [ground.value, main_.value] = c.split(","); draw(); toast("Your new theme is on") }))
}
applyPrefs()   // the first time, as the last script that it needs is here now
