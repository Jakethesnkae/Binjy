// Making Mizly your own, after the first server is connected and from Settings. Everything shows at once, on the person's own titles, and can be changed later.
/** After connecting a server: to these steps the first time, and otherwise Home. */
const untouched = () => !Object.values(prefs).some(v => v != null)
function arrive() {
  forgetHome()
  const to = untouched() && !me?.kids && !hosting ? "#/welcome" : "#/"
  location.hash === to ? void route() : location.hash = to
}
const NAV_LOOKS: [string, string][] = [["", "Solid"], ["light", "See-through"], ["clear", "Clear"]]
const NAV_MAY_GO: [string, string][] = [["lib", "Libraries"], ["watchlist", "Watchlist"], ["calendar", "Calendar"]]
const usualText = parseFloat(getComputedStyle(document.documentElement).fontSize)   // also what someone chose in their browser, and a TV's own
function wearLayout() {
  const d = document.documentElement.dataset, set = (name: string, to?: string | false) => { if (to) d[name] = to; else delete d[name] }
  set("nav", !TV && prefs.nav === "top" && "top"); set("navLook", prefs.navLook); set("navNames", prefs.navNames === false && "off")
  set("names", prefs.names === false && "off"); set("scene", prefs.scene)
  document.documentElement.style.fontSize = prefs.text ? usualText * prefs.text / 100 + "px" : ""
  drawSide()
}
/** Small pages as they look with the choices of now. They change along with them. */
const VIEWS = {home: "Home", title: "Title page", library: "Library", player: "Player"}
function lookAlike(items: Card[], view: keyof typeof VIEWS = "home") {
  const top = items[0], n = el("div", {className: "look-like"}), wide = (i: Card) => el("img", {alt: "", src: picture(i.server, i.poster, "wide"), onerror: e => (e.target as Element).remove()})
  let was = ""
  const draw = () => {
    const now = JSON.stringify([prefs.rows, prefs.hero, prefs.navOff, prefs.surprise, view, prefs.names, prefs.scene, prefs.pauseText, store.get("borderless")]); if (now === was) return
    was = now
    const buttons = 5 - NAV_MAY_GO.filter(([name]) => prefs.navOff?.includes(name)).length + (prefs.surprise ? 1 : 0), big = prefs.hero !== false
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
    n.replaceChildren(...(view === "player" ? [] : [el("div", {className: "rail"}, ...Array.from({length: buttons}, () => el("i")))]), el("div", {className: "page" + (view === "library" || view === "home" && !big ? " only-rows" : "")}, ...page))
    for (const b of tabs.children) b.ariaPressed = String((b as HTMLElement).dataset.view === view)
  }
  const tabs = el("div", {className: "tabs", ariaLabel: "Preview"}, ...(Object.keys(VIEWS) as (keyof typeof VIEWS)[]).map(v => { const b = el("button", {type: "button", onclick: () => { view = v; draw() }}, VIEWS[v]); b.dataset.view = v; return b }))
  const liked = () => { if (n.isConnected) draw(); else removeEventListener("liked", liked) }
  draw(); setTimeout(() => addEventListener("liked", liked)); n.inert = true; n.ariaHidden = "true"
  return Object.assign(el("div", {className: "look"}, n, tabs), {turn(to: keyof typeof VIEWS) { view = to; draw() }})
}
const ownTitles = async () => { await wantHome().catch(() => {}); return oneEach(home?.rows.flatMap(r => r.items).filter(i => i.kind !== "episode") ?? []) }
const menuChoices = () => group(
  ...(TV ? [] : [option("Where it is", "On phones it stays at the bottom", el("select", {className: "set", onchange: e => setPref("nav", e.target.value || undefined)}, ...[["", "On the side"], ["top", "On top"]].map(([value, text]) => el("option", {value, selected: (prefs.nav ?? "") === value}, text))))]),
  option("Background", "", el("select", {className: "set", onchange: e => setPref("navLook", e.target.value || undefined)}, ...NAV_LOOKS.map(([value, text]) => el("option", {value, selected: (prefs.navLook ?? "") === value}, text)))),
  option("Show names", "Without them there are only pictures", flip("navNames", true)),
  ...NAV_MAY_GO.map(([name, text]) => option(text, "Its button in the menu", el("input", {type: "checkbox", role: "switch", checked: !prefs.navOff?.includes(name), onchange: e => setPref("navOff", [...(prefs.navOff ?? []).filter(n => n !== name), ...(e.target.checked ? [] : [name])])}))),
  ...(TV ? [] : [option("Search", "A button of its own in the menu. Search is always at the top too", flip("searchTab"))]),
  option("Surprise me", "A button that picks something you haven't seen", flip("surprise")))
const homeChoices = () => group(
  option("The big picture", "A few titles in large at the top", flip("hero", true)),
  option("Rows", "Continue Watching always has wide ones", el("select", {className: "set", onchange: e => setPref("rows", e.target.value || undefined)}, ...[["", "Posters"], ["wide", "Wide pictures"]].map(([value, text]) => el("option", {value, selected: (prefs.rows ?? "") === value}, text)))),
  option("Poster size", "", el("input", {type: "range", min: 90, max: 240, value: posterSize(), oninput: e => setPref("poster", +e.target.value)})),
  namesChoice(), option("Change featured titles by itself", "The big picture on Home", onOff("featured")), ...(TV ? [] : [option("Play trailers up there", "Without sound, where the media server has one", onOff("trailers"))]),
  option("Open first", "The page you see when Mizly starts", el("select", {className: "set", onchange: e => setPref("start", e.target.value)}, ...STARTS.map(([value, text]) => el("option", {value, selected: (prefs.start ?? "") === value}, text)))))
const textChoice = () => option("Text size", "Everywhere except in films", el("select", {className: "set", onchange: e => setPref("text", +e.target.value === 100 ? undefined : +e.target.value)}, ...([[90, "Smaller"], [100, "Normal"], [110, "Larger"], [120, "Largest"]] as const).map(([value, text]) => el("option", {value, selected: (prefs.text ?? 100) === value}, text))))
const namesChoice = () => option("Names under posters", "", flip("names", true))
const titleChoices = () => group(textChoice(), namesChoice(),
  option("Picture on a title's page", "", el("select", {className: "set", onchange: e => setPref("scene", e.target.value || undefined)}, ...[["", "Large"], ["soft", "Soft"], ["none", "None"]].map(([value, text]) => el("option", {value, selected: (prefs.scene ?? "") === value}, text)))))
SETTINGS.titles = async () => { const look = lookAlike(await ownTitles(), "title"); return () => show(bar("Titles and text", "#/settings/appearance"), el("div", {className: "yours"}, look, titleChoices())) }
SETTINGS.buttons = async () => { const look = lookAlike(await ownTitles()); return () => show(bar("Menu", "#/settings/appearance"), el("div", {className: "yours"}, look, menuChoices())) }
SETTINGS.home = async () => { const look = lookAlike(await ownTitles()); return () => show(bar("Home page", "#/settings/appearance"), el("div", {className: "yours"}, look, homeChoices())) }
/** Something they haven't seen, from a library, genre and order that luck picks. */
pages.surprise = async () => {
  await wantHome()
  const any = <T>(all: T[]) => all[Math.floor(Math.random() * all.length)], libraries = myLibraries()
  for (const lib of libraries.map(l => ({l, n: Math.random()})).sort((a, b) => a.n - b.n).map(x => x.l)) {
    const genre = any(await genresOf([lib]).catch(() => null) ?? [""]) ?? ""
    for (const g of new Set([genre, ""])) {
      const books = readLibraries([lib], {sort: any(["", "added", "released", "rating"]), genre: g, unseen: true}); await books.read().catch(() => {})
      const one = any(books.out.filter(i => !i.seen)); if (one) { location.replace(itemLink(one)); return }
    }
  }
  return () => show(el("div", {className: "empty"}, el("h1", {}, "Nothing left to surprise you with"), el("p", {}, "You have seen everything in your libraries."), el("a", {href: "#/", className: "main"}, "Home")))
}
pages.welcome = async () => {
  const look = lookAlike(await ownTitles())
  const steps: [string, string, () => Kid[]][] = [
    ["Pick your colors", "The whole app changes as you choose.", () => { const {list, draw} = themeList(); draw(); return [list] }],
    ["Pick a style", "The shape of buttons, cards and menus.", () => [styleList(), group(textChoice(), option("Colors from artwork", "Tints the page to match what you're looking at", onOff("color")))]],
    ["Your menu", "Where it is, and what's in it.", () => [menuChoices()]],
    ["Your Home page", "What you see first.", () => [homeChoices()]],
    ["While you watch", "Your usual languages, and what Mizly may skip.", () => [group(
      option("Audio language", "Used when a title has it", choose("audio", [["", "Server's choice"], ...Object.entries(LANGUAGES)])),
      option("Subtitles", "Used when a title has them", choose("subs", [["", "Server's choice"], ["off", "Off"], ...Object.entries(LANGUAGES)])),
      shapeOption(), option("Description while paused", "What the film or episode is about", flip("pauseText")),
      option("Skip intros by itself", "Where the server knows where one is. Not while watching together", flip("skipIntro")), option("Skip credits by itself", "Goes to what comes after them, or to the next episode", flip("skipCredits")),
      option("Next episode", "How long you can still choose to stay", number("nextIn", 10, [[0, "At once"], ...[5, 10, 15, 30].map((n): [number, string] => [n, `${n} seconds`]), [-1, "Only when I press it"]])), ...warmOptions())]],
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
    side.replaceChildren(el("h1", {tabIndex: -1}, "You're connected"), el("p", {className: "say"}, "You can change all of it later in Settings."), el("br"), group(
      line({lead: pic("play"), title: "Use the default settings", sub: "Goes straight to Home", onclick: done}), line({lead: pic("settings"), title: "Choose my own", sub: "Colors, style, menu, Home and how things play", onclick: own})))
    show(el("div", {className: "yours"}, look, side)); if (TV) side.querySelector("button")!.focus()
  }
  return () => { show(skip, el("div", {className: "yours"}, look, side)); draw(false) }
}
