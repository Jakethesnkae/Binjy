// How this Mizly is doing and who is on it, for the owner and the admins they choose.
const size = (bytes: number) => { const n = bytes < 1 ? 0 : Math.min(4, Math.floor(Math.log10(bytes) / 3)); return `${(bytes / 1000 ** n).toFixed(n > 2 ? 1 : 0)} ${["bytes", "KB", "MB", "GB", "TB"][n]}` }
const tile = (value: string | number, label: string) => el("div", {}, el("b", {}, String(value)), el("span", {}, label))

/** Bars over time. Hovering, tapping or sliding over them reads one out; otherwise the line above says which was the highest. */
function chart(title: string, bars: {when: string, tick?: string, value: number}[], say: (n: number) => string) {
  const most = Math.max(...bars.map(b => b.value)), top = bars.find(b => b.value === most)!, rest = most ? `Most: ${say(most)}, ${top.when}` : "Nothing yet"
  const said = el("span", {}, rest), columns = bars.map(b => el("i", {style: `--v:${most ? b.value / most * 100 : 0}%`, className: b.value ? "" : "none"}))
  const plot: HTMLDivElement = el("div", {className: "plot", role: "img", ariaLabel: `${title}. ${rest}`}, ...columns)
  const read = (e: PointerEvent) => {
    const at = plot.getBoundingClientRect(), n = Math.max(0, Math.min(bars.length - 1, Math.floor((e.clientX - at.left) / at.width * bars.length)))
    columns.forEach((c, m) => c.classList.toggle("on", m === n)); said.textContent = `${bars[n].when}: ${say(bars[n].value)}`
  }
  plot.onpointermove = plot.onpointerdown = read
  plot.onpointerleave = () => { columns.forEach(c => c.classList.remove("on")); said.textContent = rest }
  return el("section", {className: "chart", ariaLabel: title}, el("h3", {}, title), said, plot, el("div", {className: "ticks"}, ...bars.map(b => el("small", {}, b.tick ?? ""))))
}
/** A few amounts beside each other, the biggest first. */
function shares(title: string, all: [string, number][], none: string, say = (n: number) => n.toLocaleString()) {
  const some = all.filter(([, n]) => n).sort((a, b) => b[1] - a[1]), most = Math.max(...some.map(([, n]) => n))
  return el("section", {className: "chart", ariaLabel: title}, el("h3", {}, title), ...(some.length ? some.map(([name, n]) => el("div", {className: "share"}, el("span", {}, name), el("i", {style: `--v:${n / most * 100}%`}), el("b", {}, say(n)))) : [el("span", {}, none)]))
}
const ON = {web: "Browser", android: "Android", ios: "iPhone and iPad", tv: "TV", windows: "Windows", mac: "Mac", linux: "Linux"}
/** What someone connected themselves, in words. */
const kindsOf = (p: User) => (p.kinds ?? "").split(",").filter(Boolean) as ServerType[], uses = (p: User) => kindsOf(p).map(k => KINDS[k][0]).join(", ")
/** Who this Mizly is for: what people connected, and how many come. */
function audience(people: User[]) {
  const count = (is: (kinds: ServerType[]) => boolean) => people.filter(p => is(kindsOf(p))).length, kinds = Object.keys(KINDS) as ServerType[], week = 7 * 864e5, now = Date.now()
  const joined = Array.from({length: 12}, (_, n) => { const from = now - (12 - n) * week; return {when: `week from ${new Date(from).toLocaleDateString([], {month: "short", day: "numeric"})}`, tick: n % 4 ? "" : new Date(from).toLocaleDateString([], {month: "short", day: "numeric"}), value: people.filter(p => { const at = +new Date(p.joined ?? 0); return at > from && at <= from + week }).length} })
  return [shares("People using", kinds.map(k => [KINDS[k][0], count(has => has.includes(k))]), "Nobody connected a server yet"),
    shares("Servers per person", [["Only one kind", count(has => has.length === 1)], ["More kinds", count(has => has.length > 1)], ["None yet", count(has => !has.length)]], ""),
    chart("New accounts", joined, n => String(n))]
}
const total = (all: Record<string, number> = {}) => Object.values(all).reduce((a, b) => a + b, 0)
/** The last day by the hour, or the last week by the day, in this person's own time. Hours when Mizly was off are empty. */
function busy({hours}: Overview, week: boolean) {
  const now = Math.floor(Date.now() / 36e5), known = new Map(hours.map(h => [h.at, h])), part = (d: Date, o: Intl.DateTimeFormatOptions) => d.toLocaleString([], o), bars = new Map<string, {when: string, tick: string, peak: number, carried: number, straight: number}>()
  for (let at = now - (week ? 167 : 23); at <= now; at++) {
    const d = new Date(at * 36e5), key = week ? d.toDateString() : String(at), h = known.get(at), one = bars.get(key) ?? {when: part(d, week ? {weekday: "long"} : {weekday: "short", hour: "numeric"}), tick: week ? part(d, {weekday: "short"}) : (now - at) % 6 === 5 ? part(d, {hour: "numeric"}) : "", peak: 0, carried: 0, straight: 0}
    one.peak = Math.max(one.peak, h?.peak ?? 0); one.carried += h?.carried ?? 0; one.straight += total(h?.straight); bars.set(key, one)
  }
  const all = [...bars.values()].slice(week ? -7 : 0), some = hours.filter(h => week || h.at > now - 24), of = (kind: string, names: Record<string, string>) => Object.entries(names).map(([id, name]): [string, number] => [name, some.reduce((n, h) => n + (h.plays[`${kind} ${id}`] ?? 0), 0)])
  const bytes = (is: (key: string) => boolean) => some.reduce((n, h) => n + total(Object.fromEntries(Object.entries(h.straight).filter(([key]) => is(key)))), 0)
  return [chart("People watching at once", all.map(b => ({...b, value: b.peak})), n => String(n)), chart("Video through Mizly", all.map(b => ({...b, value: b.carried})), size),
    chart("Video straight from media servers", all.map(b => ({...b, value: b.straight})), size),
    shares("How video reached people", [["Direct", bytes(k => k.startsWith("direct "))], ["Home network", bytes(k => k.startsWith("home "))], ["Through Mizly", some.reduce((n, h) => n + h.carried, 0)]], "Nothing played yet", size),
    shares("Straight video by server", Object.entries(KINDS).map(([id, [name]]) => [name, bytes(k => k.endsWith(" " + id))]), "Nothing yet", size),
    shares("How titles played", of("how", HOW), "Nothing played yet"), shares("Watched on", of("on", ON), "Nothing played yet"),
    shares("Played from", of("from", Object.fromEntries(Object.entries(KINDS).map(([id, [name]]) => [id, name]))), "Nothing played yet")]
}
function machineTiles({machine: m, since, version}: Overview) {
  const up = Math.floor((Date.now() - since) / 6e4), part = (n: number, of: number) => Math.round(n / of * 100) + "%"
  return [...(m.memory && m.free ? [tile(part(m.memory - m.free, m.memory), `of ${size(m.memory)} memory in use`)] : []), ...(m.load !== undefined ? [tile(part(m.load, m.cores), `busy, ${plural(m.cores, "processor core", "processor cores")}`)] : []),
    ...(m.disk && m.left ? [tile(size(m.left), `free of ${size(m.disk)} disk`)] : []), tile(up < 120 ? up + " min" : up < 2880 ? Math.floor(up / 60) + " hr" : Math.floor(up / 1440) + " days", "since the last restart" + (version && `, version ${version.slice(0, 7)}`))]
}

type Signing = {at: number, trouble: string, waiting: {project: string, tag: string, commit: string, see: string, changes: string, agreed: boolean}[]}
const PROJECTS: Record<string, string> = {Mizly: "Website, servers and the pages in every app", "mizly-desktop": "Windows, Mac and Linux", "Mizly-android": "Android and Fire TV"}
/** New versions that wait for the owner. mizly-release on this server signs them after a yes. */
function signLines(s: Signing, draw: (s: Signing) => void) {
  const late = Date.now() / 1000 - s.at > 900
  return [el("h2", {}, "New versions"), ...(s.trouble ? [el("p", {className: "bad", role: "alert"}, "The last one couldn't be signed: " + s.trouble)] : []), ...(late ? [el("p", {className: "lead"}, `This server last looked for new versions ${new Date(s.at * 1000).toLocaleString()}. It should do that every minute.`)] : []),
    ...(s.waiting.length ? s.waiting.map(w => el("section", {className: "to-sign", ariaLabel: w.project}, el("b", {}, PROJECTS[w.project] ?? w.project), el("small", {}, w.tag === "next" ? w.commit.slice(0, 7) : w.tag), el("p", {}, w.changes),
      el("div", {className: "acts"}, w.agreed ? el("span", {role: "status"}, "Being signed. This can take a few minutes") : el("button", {type: "button", className: "main", onclick: async e => {
        const b = e.currentTarget as HTMLButtonElement; b.disabled = true
        try { draw(await api<Signing>("/api/signing", {project: w.project, commit: w.commit})) } catch (x) { toast(reason(x)); b.disabled = false }
      }}, "Sign and publish"), el("a", {href: w.see, target: "_blank", rel: "noopener"}, "See changes")))) : s.trouble ? [] : [el("p", {className: "lead"}, "Everything is signed and out.")]),
    ...(s.waiting.some(w => !w.agreed) ? [el("p", {className: "lead"}, "Only sign what you merged yourself. Everybody gets it.")] : [])]
}

Object.assign(pages, {
  async admin(part = "") {
    if (!isAdmin()) return pages[""]()
    const team = await api<Team>("/api/people")
    if (part === "people") return () => {
      const list = el("div", {className: "group"}), find = el("input", {type: "search", placeholder: "Name, email or Plex", ariaLabel: "Find someone"})
      const draw = () => {
        const want = find.value.trim().toLowerCase(), some = team.people.filter(p => (p.name + " " + p.email + " " + uses(p)).toLowerCase().includes(want))
        list.replaceChildren(...(want ? [] : [line({lead: el("i", {className: "badge plain"}, icon("plus")), title: "Invite someone", sub: "Makes a link that works once", onclick: inviteSheet}), ...team.invites.map(inviteLine)]), ...some.slice(0, 100).map(personLine))
        rest.textContent = some.length > 100 ? `And ${some.length - 100} more. Search to find them.` : some.length ? "" : "Nobody by that name."
      }
      const rest = el("p", {className: "lead"})
      find.oninput = draw; draw()
      show(bar("People", "#/admin"), ...(team.people.length > 3 ? [el("label", {className: "find"}, icon("search"), find)] : []), list, rest)
    }
    const askSigning = () => me!.role === "owner" ? api<Signing | null>("/api/signing").catch(() => null) : null, [now, set, sign] = await Promise.all([api<Overview>("/api/admin"), api<Settings>("/api/settings"), askSigning()]), week = Date.now() - 7 * 864e5
    const recent = team.people.filter(p => p.seen && +new Date(p.seen) > week).length, fresh = team.people.filter(p => p.joined && +new Date(p.joined) > week).length
    const tiles = el("div", {className: "tiles three"}), computer = el("div", {className: "tiles"}), charts = el("div", {className: "charts"}), spans = el("div", {className: "tabs"})
    const live = (o: Overview) => {
      tiles.replaceChildren(tile(o.watching, "watching now"), tile(o.rooms, o.rooms === 1 ? "watch party" : "watch parties"), tile(team.people.length, `${team.people.length === 1 ? "account" : "accounts"}, ${fresh} new this week`), tile(recent, "here this week"), tile(`${o.flow} of ${o.most}`, "Mbps of video through Mizly"), tile(o.straight, "Mbps straight from media servers"))
      computer.replaceChildren(...machineTiles(o))
    }
    const draw = (week: boolean) => {
      for (const b of spans.children) b.ariaPressed = String((b.textContent === "7 days") === week)
      charts.replaceChildren(...busy(now, week))
    }
    spans.append(...["24 hours", "7 days"].map((name, n) => el("button", {type: "button", onclick: () => draw(!!n)}, name)))
    const signs = el("div", {className: "signs"}), drawSigns = (s: Signing | null) => signs.replaceChildren(...(s ? signLines(s, drawSigns) : []))
    drawSigns(sign)
    return () => {
      show(el("h1", {}, "Admin"), signs, tiles,
        group(line({lead: pic("people"), title: "People", sub: plural(team.people.length, "account", "accounts") + (team.invites.length ? `, ${plural(team.invites.length, "invite", "invites")} waiting` : ""), href: "#/admin/people"}),
          line({lead: pic("activity"), title: "Playing on your servers", sub: "Only the ones you connected yourself", href: "#/activity"})),
        el("h2", {}, "Who uses Mizly"), el("div", {className: "charts"}, ...audience(team.people)),
        el("h2", {}, "How busy it was"), spans, charts,
        el("p", {className: "lead"}, "Nobody can see here who watched what. Most video goes straight from the media server to the viewer. It only comes through Mizly for shared servers, for people without a login on the server, and when a server can't be reached directly. What goes straight is an estimate, from the time watched and the file's bitrate."),
        el("h2", {}, "The computer it runs on"), computer,
        el("h2", {}, "This Mizly"), group(...settingLines(set)))
      live(now); draw(false)
      const every = setInterval(() => { if (!tiles.isConnected) return clearInterval(every); if (!document.hidden) { api<Overview>("/api/admin").then(live, () => {}); if (sign) askSigning()!.then(s => s && drawSigns(s)) } }, 10000)
    }
  },
})
