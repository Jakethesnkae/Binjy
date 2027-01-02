// Making Mizly your own, after the first server is connected and from Settings. Everything shows at once, on the person's own titles, and can be changed later.
/** After connecting a server: to these steps the first time, and otherwise Home. */
const untouched = () => !Object.values(prefs).some(v => v != null)
function arrive() {
  forgetHome()
  const to = untouched() && !me?.kids && !hosting ? "#/welcome" : "#/"
  location.hash === to ? void route() : location.hash = to
}
const NAV_LOOKS: [string, string][] = [["", "Solid"], ["light", "Translucent"], ["clear", "Transparent"]]
const SIDES: [string, string][] = [["", "Opens when you point at it"], ["wide", "Wide"], ["narrow", "Narrow"]]
const roomy = matchMedia("(min-width:1000px)")   // below this a wide menu takes too much of the page
const pointing = matchMedia("(hover:hover) and (min-width:700px)")
for (const size of [roomy, pointing]) size.addEventListener("change", () => wearLayout())
/** A finger can't point at a menu without pressing it, so there it's always wide. "open" is what the first one was called before it became the usual one. */
const sideNow = () => menuOnTop() || TV || prefs.side === "narrow" || prefs.navNames === false ? "" : prefs.side !== "wide" && !me?.kids && pointing.matches ? "open" : roomy.matches ? "wide" : ""
const NAV_MAY_GO: [string, string][] = [["lib", "Libraries"], ["foryou", "For You"], ["watchlist", "Watchlist"], ["calendar", "Calendar"], ["settings/downloads", "Downloads"]]
const usualText = parseFloat(getComputedStyle(document.documentElement).fontSize)   // also what someone chose in their browser, and a TV's own
function wearLayout() {
  const d = document.documentElement.dataset, set = (name: string, to?: string | false) => { if (to) d[name] = to; else delete d[name] }
  set("nav", menuOnTop() && "top"); set("navLook", prefs.navLook); set("side", sideNow()); set("navNames", prefs.navNames === false && "off")
  set("names", prefs.names === false && "off"); set("spoilers", prefs.spoilers && "hide"); set("scene", prefs.scene)
  document.documentElement.style.fontSize = size_("text") ? usualText * size_("text")! / 100 + "px" : ""
  drawSide()
}
/** Small pages as they look with the choices of now. They change along with them. */
const VIEWS = {home: "Home", title: "Title page", library: "Library", player: "Player"}
function lookAlike(items: Card[], view: keyof typeof VIEWS = "home") {
  const top = items[0], n = el("div", {className: "look-like"}), wide = (i: Card) => el("img", {alt: "", src: picture(i.server, i.poster, "wide"), onerror: e => (e.target as Element).remove()})
  let was = ""
  const draw = () => {
    const now = JSON.stringify([prefs.rows, prefs.hero, prefs.navOff, prefs.surprise, view, prefs.names, prefs.scene, prefs.pauseText, store.get("borderless"), {...document.documentElement.dataset}, $("side").innerHTML]); if (now === was) return
    was = now
    const big = prefs.hero !== false
    const shelf = (from: number, flat: boolean) => {
      const some = [...items.slice(from), ...items.slice(0, from)].slice(0, 8), cells = some.length ? some : Array.from({length: 6}, () => null)
      return el("div", {className: "strip" + (flat ? " wide" : "")}, ...cells.map(i => el("div", {}, el("div", {className: "art"}, ...(i ? [flat ? wide(i) : showPicture(el("img", {alt: ""}), i.server, i.poster)] : [])), ...(prefs.names === false && !flat ? [] : [el("small", {translate: false}, i?.title ?? "")]))))
    }
    const name = el("b", {translate: false}, top?.title ?? "Mizly"), back = top ? [wide(top)] : [], acts = el("div", {className: "acts"}, el("span", {}, "Play"), el("span", {}, "Watch together")), flat = prefs.rows === "wide"
    const page = {
      home: () => big ? [...back, name, acts, shelf(0, flat)] : [shelf(0, flat), shelf(3, flat)],
      title: () => [...(prefs.scene === "none" ? [] : back), name, el("small", {}, String(top?.sub ?? "")), acts, el("p", {}, el("i"), el("i"), el("i"))],
      library: () => [shelf(0, false), shelf(2, false)],
      player: () => [...back, ...(prefs.pauseText ? [el("p", {}, el("i"), el("i"))] : []), el("div", {className: "line"}), el("div", {className: "acts"}, icon("play"), name)],
    }[view]()
    n.dataset.view = view; n.dataset.shape = store.get("borderless") ?? "on"
    n.replaceChildren(...(view === "player" ? [] : [el("div", {translate: false, className: "rail " + $("side").className}, ...[...$("side").children].map(a => el("span", {className: a.className}, ...a.cloneNode(true).childNodes)))]), el("div", {className: "page" + (view === "library" || view === "home" && !big ? " only-rows" : "")}, ...page))
    for (const b of tabs.children) b.ariaPressed = String((b as HTMLElement).dataset.view === view)
  }
  const tabs = el("div", {className: "tabs", ariaLabel: "Preview"}, ...(Object.keys(VIEWS) as (keyof typeof VIEWS)[]).map(v => { const b = el("button", {type: "button", onclick: () => { view = v; draw() }}, VIEWS[v]); b.dataset.view = v; return b }))
  const liked = () => { if (n.isConnected) setTimeout(draw); else removeEventListener("liked", liked) }   // after the menu got its own language
  draw(); setTimeout(() => addEventListener("liked", liked)); n.inert = true; n.ariaHidden = "true"
  return Object.assign(el("div", {className: "look"}, n, tabs), {turn(to: keyof typeof VIEWS) { view = to; draw() }})
}
const ownTitles = async () => { await wantHome().catch(() => {}); return oneEach(home?.rows.flatMap(r => r.items).filter(i => i.kind !== "episode") ?? []) }
const menuChoices = () => group(
  option("Menu position", TV ? "" : "Always at the bottom on phones", el("select", {className: "set", onchange: e => gently(() => setPref("nav", e.target.value))}, ...[["side", "Side"], ["top", "Top"]].map(([value, text]) => el("option", {value, selected: menuOnTop() === (value === "top")}, text)))),
  option("Side menu", "When the menu is at the side", el("select", {className: "set", onchange: e => gently(() => setPref("side", e.target.value || undefined))}, ...SIDES.map(([value, text]) => el("option", {value, selected: (prefs.side ?? "").replace("open", "") === value}, text)))),
  option("Background", "", el("select", {className: "set", onchange: e => setPref("navLook", e.target.value || undefined)}, ...NAV_LOOKS.map(([value, text]) => el("option", {value, selected: (prefs.navLook ?? "") === value}, text)))),
  option("Show labels", "Turn off to show only icons", flip("navNames", true)),
  ...(TV ? [] : [option("Search", "Show in the menu. Search is always at the top too", flip("searchTab"))]),
  option("Surprise me", "Picks something you haven't watched", flip("surprise")))
/** What's in the menu, in their own order. Home stays first and Settings last. */
const menuButtons = () => ordered(() => inTurn(NAV_MAY_GO, ([name]) => name).filter(([name]) => name === "settings/downloads" ? mayKeep : name !== "watchlist" && name !== "calendar" || !!store.get(name)).map(([name, text]) => ({key: name, title: text, trail:
  el("input", {type: "checkbox", role: "switch", ariaLabel: `Show ${text}`, checked: !prefs.navOff?.includes(name), onchange: e => setPref("navOff", [...(prefs.navOff ?? []).filter(n => n !== name), ...(e.target.checked ? [] : [name])])})})), keys => setPref("navOrder", keys))
/** Puts things in the order someone gave them. New ones come after those. */
const inTurn = <T>(all: T[], name: (of: T) => string, order = prefs.navOrder ?? []) => { const place = (i: T) => { const n = order.indexOf(name(i)); return n < 0 ? order.length : n }; return [...all].sort((a, b) => place(a) - place(b)) }
const homeChoices = () => group(
  option("Featured banner", "Large featured titles at the top of Home", flip("hero", true)),
  option("Rows", "Continue Watching always uses wide images", el("select", {className: "set", onchange: e => setPref("rows", e.target.value || undefined)}, ...[["", "Posters"], ["wide", "Wide images"]].map(([value, text]) => el("option", {value, selected: (prefs.rows ?? "") === value}, text)))),
  option("Poster size", "", el("input", {type: "range", min: 90, max: 240, value: posterSize(), oninput: e => setPref(sized("poster"), +e.target.value)})),
  option("Rotate featured titles automatically", "The banner on Home", onOff("featured")), ...(TV ? [] : [option("Play trailers in the banner", "Muted, when your server has one", onOff("trailers"))]))
/** The rows on Home by name, in their own order and with the ones they don't want. */
const ownRows = <T extends {title: string}>(rows: T[], all?: boolean) => inTurn(rows, r => r.title, prefs.rowOrder ?? []).filter(r => all || !prefs.rowsOff?.includes(r.title))
const rowChoices = () => ordered(() => ownRows(home?.rows ?? [], true).map(({title}) => ({key: title, title, trail:
  el("input", {type: "checkbox", role: "switch", ariaLabel: `Show ${title}`, checked: !prefs.rowsOff?.includes(title), onchange: e => setPref("rowsOff", [...(prefs.rowsOff ?? []).filter(t => t !== title), ...(e.target.checked ? [] : [title])])})})), keys => setPref("rowOrder", keys))
const textChoice = () => option("Text size", "Doesn't change subtitles", el("select", {className: "set", onchange: e => setPref(sized("text"), +e.target.value)}, ...([[90, "Smaller"], [100, "Normal"], [110, "Larger"], [120, "Largest"]] as const).map(([value, text]) => el("option", {value, selected: (size_("text") ?? 100) === value}, text))))
const namesChoice = () => option("Titles under posters", "", flip("names", true)), labelsChoice = () => option("Quality on posters", "Such as 4K, in the corner", flip("labels", true))
const titleChoices = () => group(textChoice(), namesChoice(), labelsChoice(),
  option("Hide spoilers", "Pictures and descriptions of episodes you haven't watched", flip("spoilers")),
  option("Title page background", "", el("select", {className: "set", onchange: e => setPref("scene", e.target.value || undefined)}, ...[["", "Large"], ["soft", "Soft"], ["none", "None"]].map(([value, text]) => el("option", {value, selected: (prefs.scene ?? "") === value}, text)))))
SETTINGS.titles = async () => { const look = lookAlike(await ownTitles(), "title"); return () => show(bar("Titles and text", "#/settings/appearance"), el("div", {className: "yours"}, look, titleChoices())) }
SETTINGS.buttons = async () => { const look = lookAlike(await ownTitles()); return () => show(bar("Menu", "#/settings/appearance"), el("div", {className: "yours"}, look, el("div", {}, menuChoices(), el("h2", {}, "Buttons"), menuButtons()))) }
SETTINGS.home = async () => { const look = lookAlike(await ownTitles()); return () => show(bar("Home page", "#/settings/appearance"), el("div", {className: "yours"}, look, el("div", {}, homeChoices(), ...(home?.rows.length ? [el("h2", {}, "Rows on Home"), rowChoices()] : [])))) }
/** Something they haven't seen, from a library, genre and order that luck picks. Fails if it's only missing because a server didn't answer. */
async function lucky(libraries: Library[]) {
  let wrong: unknown
  const any = <T>(all: T[]) => all[Math.floor(Math.random() * all.length)]
  for (const lib of libraries.map(l => ({l, n: Math.random()})).sort((a, b) => a.n - b.n).map(x => x.l)) {
    const genre = any(await genresOf([lib]).catch(() => null) ?? [""]) ?? ""
    for (const g of new Set([genre, ""])) {
      const books = readLibraries([lib], {sort: any(["", "added", "released", "rating"]), genre: g, unseen: true}); await books.read().catch(e => { wrong = e })
      const one = any(books.out.filter(i => !i.seen)); if (one) return one
    }
  }
  if (wrong) throw wrong
}
pages.surprise = async () => {
  await wantHome(); mustReach()
  const one = await lucky(myLibraries()); if (one) { location.replace(itemLink(one)); return }
  return () => show(el("div", {className: "empty"}, el("h1", {}, "Nothing left to surprise you with"), el("p", {}, "You've watched everything in your libraries."), el("a", {href: "#/", className: "main"}, "Home")))
}
pages.welcome = async () => {
  const look = lookAlike(await ownTitles())
  const steps: [string, string, () => Kid[]][] = [
    ["Pick your colors", "Changes apply right away.", () => { const {list, draw} = themeList(); draw(); return [list] }],
    ["Pick a style", "The shape of buttons, cards and menus.", () => [styleList(), group(textChoice(), option("Colors from artwork", "Matches the background to each title's artwork", onOff("color")))]],
    ["Your menu", "Choose its position and buttons.", () => [menuChoices(), menuButtons()]],
    ["Your Home page", "What you see first.", () => [homeChoices()]],
    ["Playback", "Your languages, and what to skip.", () => [group(
      option("Audio language", "Used when available", choose("audio", [["", "Server default"], ...Object.entries(LANGUAGES)])),
      option("Subtitles", "Used when available", choose("subs", [["", "Server default"], ["off", "Off"], ...Object.entries(LANGUAGES)])),
      shapeOption(), option("Show description when paused", "What the movie or episode is about", flip("pauseText")),
      option("Skip intros automatically", "When your server has intro markers. Not in Watch together", flip("skipIntro")), option("Skip credits automatically", "Jumps to the next scene or episode", flip("skipCredits")),
      option("Next episode", "How long the countdown lasts", number("nextIn", 10, [[0, "Immediately"], ...[5, 10, 15, 30].map((n): [number, string] => [n, `${n} seconds`]), [-1, "Don't play automatically"]])), ...warmOptions())]],
  ]
  let at = 0
  const side = el("div"), done = () => { setPref("welcomed", true); location.hash = "#/" }, skip = el("button", {type: "button", className: "skip", onclick: done}, "Skip")
  const draw = (moved = true) => {
    const [title, text, body] = steps[at], last = at === steps.length - 1, h = el("h1", {tabIndex: -1}, title), dots = el("div", {className: "step", ariaLabel: `Step ${at + 1} of ${steps.length}`}, ...steps.map((_, n) => el("i", {className: n <= at ? "on" : ""})))
    dots.setAttribute("role", "img")
    side.replaceChildren(dots, h, el("p", {className: "say"}, text), el("br"), ...body(),
      el("div", {className: "go"}, ...(at ? [el("button", {type: "button", onclick: () => { at--; draw() }}, "Back")] : []), el("button", {type: "button", className: "main", onclick: () => { if (last) return done(); at++; draw() }}, last ? "Start watching" : "Next")))
    look.turn(last ? "player" : "home")
    if (moved) { scrollTo(0, 0); main.scrollTo(0, 0); TV ? side.querySelector<HTMLElement>(".go .main")!.focus() : h.focus() }
  }
  // The first time they choose: as it is, or the steps
  if (untouched()) return () => {
    const own = () => { look.parentElement!.before(skip); draw() }
    side.replaceChildren(el("h1", {tabIndex: -1}, "You're connected"), el("p", {className: "say"}, "You can change this later in Settings."), el("br"), group(
      line({lead: pic("play"), title: "Use the default settings", sub: "Goes straight to Home", onclick: done}), line({lead: pic("settings"), title: "Customize", sub: "Colors, style, menu, Home and playback", onclick: own})))
    show(el("div", {className: "yours"}, look, side)); if (TV) side.querySelector("button")!.focus()
  }
  return () => { show(skip, el("div", {className: "yours"}, look, side)); draw(false) }
}
