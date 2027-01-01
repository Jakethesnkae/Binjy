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
function wearLayout() {
  const d = document.documentElement.dataset, set = (name: string, to?: string | false) => { if (to) d[name] = to; else delete d[name] }
  set("nav", !TV && prefs.nav === "top" && "top"); set("navLook", prefs.navLook); set("navNames", prefs.navNames === false && "off")
  drawSide()
}
/** A small Home as it looks with the choices of now. It changes along with them. */
function lookAlike(items: Card[]) {
  const top = items[0], n = el("div", {className: "look-like"}), wide = (i: Card) => el("img", {alt: "", src: picture(i.server, i.poster, "wide"), onerror: e => (e.target as Element).remove()})
  let was = ""
  const draw = () => {
    const now = JSON.stringify([prefs.rows, prefs.hero, prefs.navOff, prefs.surprise]); if (now === was) return
    was = now
    const buttons = 5 - NAV_MAY_GO.filter(([name]) => prefs.navOff?.includes(name)).length + (prefs.surprise ? 1 : 0), big = prefs.hero !== false
    const strip = (from: number) => { const some = [...items.slice(from), ...items.slice(0, from)].slice(0, 8); return el("div", {className: "strip" + (prefs.rows === "wide" ? " wide" : "")}, ...(some.length ? some.map(i => el("div", {className: "art"}, prefs.rows === "wide" ? wide(i) : showPicture(el("img", {alt: ""}), i.server, i.poster))) : Array.from({length: 6}, () => el("div", {className: "art"})))) }
    n.replaceChildren(el("div", {className: "rail"}, ...Array.from({length: buttons}, () => el("i"))),
      el("div", {className: "page" + (big ? "" : " only-rows")}, ...(big ? [...(top ? [wide(top)] : []), el("b", {translate: false}, top?.title ?? "Mizly"), el("div", {className: "acts"}, el("span", {}, "Play"), el("span", {}, "Watch together"))] : [strip(0)]), strip(big ? 0 : 3)))
  }
  const liked = () => { if (n.isConnected) draw(); else removeEventListener("liked", liked) }
  draw(); setTimeout(() => addEventListener("liked", liked)); n.inert = true; n.ariaHidden = "true"
  return n
}
const ownTitles = async () => { await wantHome().catch(() => {}); return oneEach(home?.rows.flatMap(r => r.items).filter(i => i.kind !== "episode") ?? []) }
const menuChoices = () => group(
  ...(TV ? [] : [option("Where it is", "On phones it stays at the bottom", el("select", {className: "set", onchange: e => setPref("nav", e.target.value || undefined)}, ...[["", "On the side"], ["top", "On top"]].map(([value, text]) => el("option", {value, selected: (prefs.nav ?? "") === value}, text))))]),
  option("Background", "", el("select", {className: "set", onchange: e => setPref("navLook", e.target.value || undefined)}, ...NAV_LOOKS.map(([value, text]) => el("option", {value, selected: (prefs.navLook ?? "") === value}, text)))),
  option("Show names", "Without them there are only pictures", flip("navNames", true)),
  ...NAV_MAY_GO.map(([name, text]) => option(text, "Its button in the menu", el("input", {type: "checkbox", role: "switch", checked: !prefs.navOff?.includes(name), onchange: e => setPref("navOff", [...(prefs.navOff ?? []).filter(n => n !== name), ...(e.target.checked ? [] : [name])])}))),
  option("Surprise me", "A button that picks something you haven't seen", flip("surprise")))
const homeChoices = () => group(
  option("The big picture", "A few titles in large at the top", flip("hero", true)),
  option("Rows", "Continue Watching always has wide ones", el("select", {className: "set", onchange: e => setPref("rows", e.target.value || undefined)}, ...[["", "Posters"], ["wide", "Wide pictures"]].map(([value, text]) => el("option", {value, selected: (prefs.rows ?? "") === value}, text)))),
  option("Poster size", "", el("input", {type: "range", min: 90, max: 240, value: posterSize(), oninput: e => setPref("poster", +e.target.value)})),
  option("Change featured titles by itself", "The big picture on Home", onOff("featured")), ...(TV ? [] : [option("Play trailers up there", "Without sound, where the media server has one", onOff("trailers"))]),
  option("Open first", "The page you see when Mizly starts", el("select", {className: "set", onchange: e => setPref("start", e.target.value)}, ...STARTS.map(([value, text]) => el("option", {value, selected: (prefs.start ?? "") === value}, text)))))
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
    ["Pick a style", "The shape of buttons, cards and menus.", () => [styleList(), group(option("Colors from artwork", "Tints the page to match what you're looking at", onOff("color")))]],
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
