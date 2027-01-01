// Asking for movies and shows that aren't on any of someone's servers, through their own Seerr.
type Season = {number: number, episodes: number, state: string}
type Wish = {id: number, kind: "movie" | "show", title: string, year: string, poster: string, wide?: string, overview?: string, state: string, seasons?: Season[]}
const STATES: Record<string, string> = {waiting: "Waiting for approval", coming: "Processing", partly: "Partially available", here: "Ready to watch", declined: "Declined", failed: "Failed on Seerr"}

/** Their Seerr, {} when they have none, or undefined when this Mizly is too old for it. */
let seerr: {id?: string, name?: string} | undefined
let knowing = Promise.resolve()
const knowSeerr = () => knowing = api<{id?: string, name?: string}>("/api/seerr").then(s => { seerr = s }, () => { seerr = undefined }).then(() => drawSide())

const wishPicture = (w: {title: string, poster: string}) => { const none = () => el("span", {}, w.title); return el("div", {className: "art"}, w.poster ? el("img", {alt: "", loading: "lazy", src: w.poster, onerror: e => (e.target as Element).replaceWith(none())}) : none()) }
const wishLink = (w: Wish) => `#/request/${w.kind}/${w.id}`
const wishes = (title: string, all: Wish[]) => all.length ? [el("h2", {}, title), el("div", {className: "grid"}, ...all.map(w => el("a", {className: "card", href: wishLink(w)}, wishPicture(w), el("b", {}, w.title), facts(KIND[w.kind], w.year, STATES[w.state]))))] : []
/** What Seerr finds that isn't on their servers yet. A show stays when Seerr misses some of it. */
async function wishesFor(q: string, signal: AbortSignal, found?: Promise<Card[]>): Promise<Node[]> {
  await knowing
  if (!seerr?.id) return []
  try {
    const {items} = await api<{items: Wish[]}>("/api/seerr/find?" + new URLSearchParams({q}), undefined, signal)
    const have = await found ?? []
    const has = (w: Wish) => have.some(c => c.kind === w.kind && (c.ids?.includes("tmdb:" + w.id) || c.title === w.title && !!w.year && c.sub.includes(w.year)))
    return wishes(q ? "Not on your servers" : "Popular now", items.filter(w => w.state !== "here" && (w.state === "partly" || !has(w))))
  } catch (e) { return signal.aborted ? [] : [el("p", {className: "bad"}, reason(e))] }
}

pages.request = async (kind, id) => {
  let w = await api<Wish>("/api/seerr/title?" + new URLSearchParams({kind, id}))
  const page = visit
  const draw = () => {
    const open = (w.seasons ?? []).filter(s => !s.state), ticks = open.map(s => el("input", {type: "checkbox", checked: true, value: s.number, onchange: () => count()}))
    const all = el("input", {type: "checkbox", onchange: () => { for (const t of ticks) t.checked = all.checked; count() }}), ask = el("button", {className: "main", onclick: () => send()}), says = el("p", {role: "status"})
    const count = () => {
      const n = ticks.filter(t => t.checked).length
      all.checked = n === ticks.length; all.indeterminate = n > 0 && !all.checked
      ask.disabled = w.kind === "show" && !n; ask.textContent = w.kind === "movie" ? "Request" : n ? `Request ${plural(n, "season", "seasons")}` : "Choose a season"
    }
    const send = async () => {
      ask.disabled = true; says.className = ""; says.textContent = "Asking…"
      try {
        const now = await api<Partial<Wish>>("/api/seerr/ask", {kind: w.kind, id: w.id, seasons: ticks.filter(t => t.checked).map(t => +t.value)})
        w = now.id ? now as Wish : {...w, state: "waiting", seasons: w.seasons?.map((s, n) => ({...s, state: s.state || (ticks[open.indexOf(s)]?.checked ? "waiting" : "")}))}
        if (page === visit) draw()
        toast("Requested")
      } catch (e) { says.className = "bad"; says.textContent = reason(e); count() }
    }
    const can = w.kind === "movie" ? !w.state : open.length > 0
    count()
    show(el("section", {className: "hero"}, ...(w.wide || w.poster ? [el("img", {className: w.wide ? "scene" : "scene soft", alt: "", src: w.wide || w.poster, onerror: e => (e.target as Element).remove()})] : []),
      el("div", {className: "words"}, el("h1", {}, w.title), facts(KIND[w.kind], w.year, STATES[w.state]), ...(w.overview ? [el("p", {className: "about"}, el("span", {}, w.overview))] : []),
        el("div", {className: "acts"}, ...(can ? [ask] : []), ...(w.state === "here" || w.state === "partly" ? [el("a", {className: "plain", href: "#/search/" + encodeURIComponent(w.title)}, icon("search"), "Find it on your servers")] : [])),
        ...(w.kind === "show" && !w.seasons?.length ? [el("p", {}, "No season of this is out yet.")] : []), says)),
      ...(w.seasons?.length ? [el("h2", {}, "Seasons"), group(...(open.length > 1 ? [option("All seasons", "", all)] : []),
        ...w.seasons.map(s => { const at = open.indexOf(s), sub = plural(s.episodes, "episode", "episodes"); return at < 0 ? line({title: `Season ${s.number}`, sub: `${sub}, ${STATES[s.state].toLowerCase()}`}) : option(`Season ${s.number}`, sub, ticks[at]) }))] : []))
  }
  return () => { draw(); tint() }
}

// ---------- settings
SETTINGS.requests = async () => {
  await knowSeerr()
  const top = bar("Requests", "#/settings/services")
  if (seerr?.id) {
    const {id, name} = seerr, ask = (start: number) => api<{items: Wish[], more?: boolean}>("/api/seerr/asked?start=" + start), asked = await ask(0).catch(e => reason(e))
    const rows = (all: Wish[]) => all.map(w => line({lead: el("div", {className: "tiny"}, wishPicture(w)), title: w.title, sub: [w.year, STATES[w.state]].filter(Boolean).join(", "), href: wishLink(w)}))
    const list = group(), more = el("button", {type: "button", onclick: async () => {
      more.disabled = true
      try { const d = await ask(at); at += 20; list.append(...rows(d.items)); more.hidden = !d.more } catch (e) { toast(reason(e)) }
      more.disabled = false
    }}, "Show more")
    let at = 20
    if (typeof asked !== "string") { list.append(...rows(asked.items)); more.hidden = !asked.more }
    const mine = typeof asked === "string" ? [el("p", {className: "bad"}, asked)] : asked.items.length || asked.more ? [list, el("div", {className: "acts"}, more)] : [el("p", {className: "lead"}, "No requests yet. Search for a title to request what your servers don't have.")]
    return () => show(top, group(line({lead: pic("link"), title: name!, sub: "Connected", onclick: () => {
      const box = sheet(name!, el("p", {}, "Your requests stay on Seerr."), sureButton("Disconnect", "Tap again to disconnect", () => api("/api/connections", {remove: id}).then(() => refresh(box))))
    }})), el("h2", {}, "Your requests"), ...mine)
  }
  const back = backFromPlex("settings/requests")
  const connect = async (body: object) => { await api("/api/seerr", body); toast("Connected"); route() }
  const lead = el("p", {className: "lead"}, "Connect Seerr, Overseerr or Jellyseerr to ask for movies and shows that aren't on your servers yet."), rest = el("div")
  const address = field("Seerr address", {value: back?.address ?? "", placeholder: "192.168.1.20:5055", autocapitalize: "none", inputMode: "url"}, "The address you use in a browser")
  const find = form([address], "Next", async () => {
    const found = await api<{address: string, name: string, ways: string[]}>("/api/seerr", {address: address.input.value})
    const typed = found.ways.filter(w => w !== "plex"), names: Record<string, string> = {local: "Seerr account", jellyfin: "Jellyfin", emby: "Emby"}
    const way = el("select", {className: "set", ariaLabel: "Sign in with"}, ...typed.map(w => el("option", {value: w}, names[w])))
    const who = field(typed[0] === "local" ? "Email" : "Username", {autocapitalize: "none", autocomplete: "off"}), password = field("Password", {type: "password", autocomplete: "off", required: false}, "Only used to sign in. Mizly doesn't store it.")
    way.onchange = () => { who.firstChild!.textContent = way.value === "local" ? "Email" : "Username" }
    if (!found.ways.length) throw Error("This Seerr has every way to sign in turned off")
    find.hidden = lead.hidden = true
    rest.replaceChildren(el("p", {className: "lead"}, `Sign in to ${found.name} the way you always do.`),
      ...(found.ways.includes("plex") ? [el("button", {type: "button", className: "main", onclick: () => startPlex({page: "settings/requests", address: found.address}).catch(e => toast(reason(e)))}, "Continue with Plex")] : []),
      ...(typed.length ? [...(found.ways.includes("plex") ? [el("h2", {}, "Or with a Seerr account")] : []), form([...(typed.length > 1 ? [el("label", {}, "Sign in with", way)] : []), who, password], "Connect", () => connect({address: found.address, way: way.value, username: who.input.value, password: password.input.value}))] : []))
  })
  if (back?.key) try { await connect({address: back.address, way: "plex", key: back.key}); return } catch (e) { rest.append(el("p", {className: "bad", role: "alert"}, reason(e))) }
  return () => show(top, lead, find, rest)
}
