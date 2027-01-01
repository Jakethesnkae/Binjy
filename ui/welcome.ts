// Making Mizly your own, after the first server is connected and from Settings. Everything shows at once, on the person's own titles, and can be changed later.
/** After connecting a server: to these steps the first time, and otherwise Home. */
function arrive() {
  forgetHome()
  const to = !Object.values(prefs).some(v => v != null) && !me?.kids && !hosting ? "#/welcome" : "#/"
  location.hash === to ? void route() : location.hash = to
}
/** A small Home in the colors and shapes that are on now. */
function lookAlike(items: Card[]) {
  const top = items[0], pictures = items.slice(0, 8).map(i => el("div", {className: "art"}, showPicture(el("img", {alt: ""}), i.server, i.poster)))
  const n = el("div", {className: "look-like"}, el("div", {className: "rail"}, el("i"), el("i"), el("i"), el("i")),
    el("div", {className: "page"}, ...(top ? [el("img", {alt: "", src: picture(top.server, top.poster, "wide"), onerror: e => (e.target as Element).remove()})] : []), el("b", {translate: false}, top?.title ?? "Mizly"), el("div", {className: "acts"}, el("span", {}, "Play"), el("span", {}, "Watch together")), el("div", {className: "strip"}, ...(pictures.length ? pictures : Array.from({length: 6}, () => el("div", {className: "art"}))))))
  n.inert = true; n.ariaHidden = "true"
  return n
}
pages.welcome = async () => {
  await wantHome().catch(() => {})
  const look = lookAlike(oneEach(home?.rows.flatMap(r => r.items).filter(i => i.kind !== "episode") ?? []))
  const steps: [string, string, () => Kid[]][] = [
    ["Pick your colors", "The whole app changes as you choose.", () => { const {list, draw} = themeList(); draw(); return [list] }],
    ["Pick a style", "The shape of buttons, cards and menus.", () => [styleList(), group(option("Colors from artwork", "Tints the page to match what you're looking at", onOff("color")))]],
    ["Your Home page", "What you see first.", () => [group(
      option("Poster size", "", el("input", {type: "range", min: 90, max: 240, value: posterSize(), oninput: e => setPref("poster", +e.target.value)})),
      option("Change featured titles by itself", "The big picture on Home", onOff("featured")), ...(TV ? [] : [option("Play trailers up there", "Without sound, where the media server has one", onOff("trailers"))]),
      option("Open first", "The page you see when Mizly starts", el("select", {className: "set", onchange: e => setPref("start", e.target.value)}, ...STARTS.map(([value, text]) => el("option", {value, selected: (prefs.start ?? "") === value}, text)))))]],
    ["While you watch", "Your usual languages, and what Mizly may skip.", () => [group(
      option("Audio language", "Used when a title has it", choose("audio", [["", "Server's choice"], ...Object.entries(LANGUAGES)])),
      option("Subtitles", "Used when a title has them", choose("subs", [["", "Server's choice"], ["off", "Off"], ...Object.entries(LANGUAGES)])),
      option("Skip intros by itself", "Where the server knows where one is. Not while watching together", flip("skipIntro")), option("Skip credits by itself", "Goes to what comes after them, or to the next episode", flip("skipCredits")),
      option("Next episode", "How long you can still choose to stay", number("nextIn", 10, [[0, "At once"], ...[5, 10, 15, 30].map((n): [number, string] => [n, `${n} seconds`]), [-1, "Only when I press it"]])), ...warmOptions())]],
  ]
  let at = 0
  const side = el("div"), done = () => { setPref("welcomed", true); location.hash = "#/" }
  const draw = (moved = true) => {
    const [title, text, body] = steps[at], last = at === steps.length - 1, h = el("h1", {tabIndex: -1}, title), dots = el("div", {className: "step", ariaLabel: `Step ${at + 1} of ${steps.length}`}, ...steps.map((_, n) => el("i", {className: n <= at ? "on" : ""})))
    dots.setAttribute("role", "img")
    side.replaceChildren(dots, h, el("p", {className: "say"}, text), el("br"), ...body(),
      el("div", {className: "go"}, ...(at ? [el("button", {type: "button", onclick: () => { at--; draw() }}, "Back")] : []), el("button", {type: "button", className: "main", onclick: () => { if (last) return done(); at++; draw() }}, last ? "Start watching" : "Next")))
    if (moved) { scrollTo(0, 0); main.scrollTo(0, 0); TV ? side.querySelector<HTMLElement>(".go .main")!.focus() : h.focus() }
  }
  return () => { show(el("button", {type: "button", className: "skip", onclick: done}, "Skip"), el("div", {className: "yours"}, look, side)); draw(false) }
}
