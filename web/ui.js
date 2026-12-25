const $ = id => document.getElementById(id)
const main = $("main"), video = $("video")
// Titles and errors come from remote servers, so everything goes in as text, never as HTML.
const el = (tag, props = {}, ...kids) => { const n = Object.assign(document.createElement(tag), props); n.append(...kids); return n }
const show = (...kids) => main.replaceChildren(...kids)
const store = {get(k) { try { return localStorage.getItem(k) } catch { return null } }, set(k, v) { try { localStorage.setItem(k, v) } catch {} }}

async function api(path, body) {
  const r = await fetch(path, body && {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body)})
  const d = await r.json().catch(() => null)
  if (!r.ok) throw Object.assign(Error(d?.error || d?.message || "Something went wrong"), {status: r.status})
  return d
}

// ---------- pieces
const ICONS = {home: "M4 11 12 4l8 7v9h-5v-6H9v6H4z", movie: "M4 5h16v14H4zM8 5v14M16 5v14M4 12h4M16 12h4", show: "M3 6h18v11H3zM8 21h8M8 2l4 4 4-4",
  activity: "M5 12a7 7 0 0 1 7-7M2 12A10 10 0 0 1 12 2M19 12a7 7 0 0 1-7 7M22 12a10 10 0 0 1-10 10M12 12h.01", server: "M4 4h16v7H4zM4 13h16v7H4zM8 7.5h.01M8 16.5h.01", mail: "M3 5h18v14H3zM3 6l9 7 9-7", account: "M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21a8 8 0 0 1 16 0", back: "m15 5-7 7 7 7", next: "m9 5 7 7-7 7",
  play: "M7 4v16l13-8z", seats: "M6 12V6a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v6M3 11v8h18v-8M6 15h12M6 19v2M18 19v2"}
function icon(name) {
  const [svg, path] = ["svg", "path"].map(t => document.createElementNS("http://www.w3.org/2000/svg", t))
  svg.setAttribute("viewBox", "0 0 24 24"); svg.setAttribute("aria-hidden", "true"); path.setAttribute("d", ICONS[name]); svg.append(path)
  return svg
}
const itemLink = i => `#/item/${i.server}/${encodeURIComponent(i.id)}`
const facts = (...list) => el("p", {className: "facts"}, ...list.filter(Boolean).map(t => el("span", {}, t)))
const picture = (server, id, wide) => `/poster?server=${server}&id=${encodeURIComponent(id)}${wide ? "&wide=1" : ""}`
function art(i) {
  const img = el("img", {alt: "", loading: "lazy", src: picture(i.server, i.poster)})
  img.onerror = () => img.replaceWith(el("span", {}, i.title))
  return el("div", {className: "art"}, img, ...(i.percent ? [el("i", {style: `width:${i.percent}%`})] : []))
}
const card = (i, server) => el("a", {className: "card", href: itemLink(i)}, art(i), el("b", {}, i.title), facts(i.code, i.sub, server && i.serverName))
const grid = (items, server) => el("div", {className: "grid"}, ...items.map(i => card(i, server)))
function shelf(r, many) {
  const row = el("div", {className: "row"}, ...r.items.map(i => card(i)))
  const [back, next] = [["back", "Scroll back", -1], ["next", "Scroll forward", 1]].map(([name, ariaLabel, way]) =>
    el("button", {ariaLabel, className: "arrow", onclick: () => row.scrollBy({left: way * row.clientWidth * .85, behavior: "smooth"})}, icon(name)))
  const ends = () => { back.disabled = row.scrollLeft < 5; next.disabled = row.scrollLeft + row.clientWidth > row.scrollWidth - 5 }
  row.onscroll = ends; new ResizeObserver(ends).observe(row)
  return el("section", {ariaLabel: r.title}, el("div", {className: "head"}, el("h2", {}, r.title), ...(many ? [el("small", {}, r.serverName)] : []), back, next), row)
}
const seat = (name = "") => el("div", {className: name ? "seat taken" : "seat"}, el("b", {}, [...name.trim()][0]?.toUpperCase() ?? ""), el("span", {}, name))
const problems = errors => [...new Set(errors.map(e => `${e.server}: ${e.error}`))].map(t => el("p", {className: "bad"}, t))
const clock = s => [s / 3600, s / 60 % 60, s % 60].map(n => String(Math.floor(n)).padStart(2, "0")).join(":").replace(/^00:/, "")

// The big picture with a title on it: on the home page and on every title's own page.
function hero(i, tag, ...kids) {
  const img = el("img", {className: "scene", alt: "", src: picture(i.server, i.poster, true)})
  img.onerror = () => { img.onerror = () => img.remove(); img.classList.add("soft"); img.src = picture(i.server, i.poster) }
  return el("section", {className: "hero"}, img, el("div", {}, el(tag, {}, i.title), facts(i.code, i.sub, i.serverName), ...kids))
}
function controls(i, chooseTracks) {
  if (i.kind === "show") return [el("div", {className: "acts"}, el("a", {className: "main", href: itemLink(i)}, "See episodes"))]
  const pick = (label, tracks, none) => {
    const s = el("select", {}, ...(none ? [el("option", {value: ""}, "Off")] : []), ...tracks.map(t => el("option", {value: t.id, selected: t.default}, t.label)))
    return [s, tracks.length > (none ? 0 : 1) ? [el("label", {}, label, s)] : []]
  }
  const [audio, audioLabel] = pick("Audio", i.audio), [sub, subLabel] = pick("Subtitles", i.subs, true)
  const choice = () => ({server: i.server, id: i.id, audio: audio.value || null, sub: sub.value || null})
  const title = [i.title, i.code, i.sub].filter(Boolean).join(" "), at = Math.floor(i.resume)
  const play = el("button", {className: "main"}, icon("play"), at ? `Resume at ${clock(at)}` : "Play")
  const again = el("button", {hidden: !at}, "Start over"), together = el("button", {}, icon("seats"), "Watch together")
  play.onclick = () => openPlayer(title, choice(), at).catch(playerFail)
  again.onclick = () => openPlayer(title, choice()).catch(playerFail)
  together.onclick = async () => {
    together.disabled = true
    try { location.hash = "#/room/" + (await api("/api/room/new", {...choice(), title})).room } catch (e) { fail(e) }
  }
  return [el("div", {className: "acts"}, play, ...(chooseTracks ? [again] : []), together), ...(chooseTracks ? [el("div", {className: "acts"}, ...audioLabel, ...subLabel)] : [])]
}

// ---------- pages
let home, me
async function loadHome() {
  me = (await api("/api/auth/get-session"))?.user
  if (!me) throw Object.assign(Error("Sign in first"), {status: 401})
  home = await api("/api/home")
  const twice = l => home.libraries.some(o => o !== l && o.title === l.title)
  $("side").replaceChildren(...[["#/", "Home", "home"], ...home.libraries.map(l => [`#/lib/${l.server}/${encodeURIComponent(l.id)}/${l.kind}`,
    twice(l) ? `${l.title} (${l.serverName})` : l.title, l.kind]), ...(me.role === "owner" ? [["#/activity", "Now playing", "activity"]] : []), ["#/account", "Account", "account"]].map(([href, text, name]) => el("a", {href}, icon(name), text)))
}
const getItem = (server, id) => api("/api/item?" + new URLSearchParams({server, id}))
const pages = {
  async ""() {
    await loadHome()
    const first = home.rows[0]?.items[0]
    const top = first && await getItem(first.server, first.id).catch(() => null)   // the page still works without its big picture
    const many = new Set(home.rows.map(r => r.serverName)).size > 1
    return () => {
      show(...(top ? [hero(top, "h1", ...controls(top))] : []), ...problems(home.errors), ...home.rows.map(r => shelf(r, many)))
      if (!home.rows.length && !home.errors.length) show(...(home.servers ? [el("h1", {}, "Nothing here yet"), el("p", {}, "Your servers have no movie or show libraries you can see.")]
        : [el("h1", {}, "Add your first server"), el("p", {className: "about"}, "Connect Plex, Jellyfin, Emby or Silo, and your movies and shows appear here."), el("div", {className: "acts"}, el("a", {href: "#/connect", className: "main"}, "Add a server"))]))
    }
  },
  async lib(server, id, kind) {
    const lib = home.libraries.find(l => l.server == server && l.id == id)
    const all = grid([]), more = el("button", {}, "Show more")
    let start = 0
    const load = async () => {
      more.disabled = true
      const d = await api(`/api/library?${new URLSearchParams({server, id, kind, start})}`)
      all.append(...d.items.map(i => card(i))); start += d.items.length
      more.disabled = false; more.hidden = !d.more
    }
    more.onclick = () => load().catch(fail)
    await load()
    return () => show(el("h1", {}, lib?.title ?? "Library"), all, el("div", {className: "acts"}, more))
  },
  async search(q) {
    const d = await api("/api/search?" + new URLSearchParams({q}))
    return () => show(el("h1", {}, d.items.length ? `Results for “${q}”` : `No results for “${q}”`), ...problems(d.errors),
      d.items.length ? grid(d.items, true) : el("p", {}, "Check the spelling, or try fewer words."))
  },
  async activity() {
    const d = await api("/api/activity")
    return () => show(el("h1", {}, "Now playing"), ...problems(d.errors), ...(d.items.length ? d.items.map(p => el("article", {className: "watching"}, seat(p.user || "?"),
      el("div", {}, el("b", {}, p.title), facts(p.code, p.sub, p.paused && "Paused", p.device, p.serverName), el("progress", {max: 100, value: p.percent, ariaLabel: `${p.title} progress`})))) : [el("p", {}, "Nobody is watching right now.")]))
  },
  async item(server, id) {
    const i = await getItem(server, id), about = el("p", {className: "about"}, i.overview)
    if (i.kind !== "show") return () => show(hero(i, "h1", ...controls(i, true)), about)
    const seasons = new Map()
    for (const e of i.episodes) seasons.set(e.season, [...seasons.get(e.season) ?? [], e])
    const name = n => n === 0 ? "Specials" : `Season ${n ?? "?"}`
    const list = el("ol", {className: "eps"}), tabs = el("div", {className: "acts"})
    const open = n => {
      for (const b of tabs.children) b.ariaPressed = String(b.textContent === name(n))
      list.replaceChildren(...(seasons.get(n) ?? []).map(e => el("li", {}, el("a", {href: itemLink({server, id: e.id})}, el("span", {}, e.episode ?? ""), e.title))))
    }
    tabs.append(...[...seasons.keys()].map(n => el("button", {onclick: () => open(n)}, name(n))))
    open([...seasons.keys()].find(n => n !== 0) ?? 0)
    return () => show(hero(i, "h1"), about, tabs, list)
  },
  async account() {
    const linked = (await api("/api/auth/list-accounts")).some(a => a.providerId === "google"), can = await api("/api/auth/options")
    const google = linked ? [el("p", {}, "Google is connected")] : can.google ? [el("button", {onclick: () => toGoogle("/api/auth/link-social", "/#/account").catch(fail)}, "Connect Google")] : []
    const out = el("button", {onclick: async () => { await api("/api/auth/sign-out", {}).catch(() => {}); home = null; location.hash = "#/"; route() }}, "Sign out")
    const owner = me.role === "owner", team = owner ? await api("/api/people") : null
    const servers = await serverList(team?.people), group = owner ? peopleList(team) : ""
    return () => show(el("h1", {}, me.name), facts(me.username, me.email), el("div", {className: "acts"}, ...google, ...(owner ? [el("a", {href: "#/settings", className: "plain"}, "Settings")] : []), out), servers, group)
  },
  connect(kind, key) {
    if (kind === "plex") return key ? pickPlex(key) : startPlex()
    if (kind) return () => connectForm(kind)
    return () => show(el("h1", {}, "Add a server"), el("div", {className: "choices"},
      ...Object.entries(KINDS).map(([k, [name, about]]) => el("a", {href: "#/connect/" + k}, el("i", {}, name[0]), el("b", {}, k === "plex" ? "Sign in with Plex" : `Connect to ${name}`), el("small", {}, about)))))
  },
  async settings() {
    const s = await api("/api/settings")
    return () => settingsPage(s)
  },
  async invite(token) {
    try { await api("/api/auth/invite", {token}) }
    catch (e) { frame(false); return show(el("h1", {}, e.message), el("p", {}, "Ask for a new link, or sign in if you already have an account."), el("a", {href: "#/", className: "main"}, "Sign in")) }
    welcome("Join Watchcloud", "You're invited. Choose how to sign in from now on.", (error, back) => {
      const [name, email, password] = accountFields()
      gate("Join Watchcloud", [name, email, password, el("button", {className: "main"}, "Create account"), ...back], () => signUp(name, email, password)).textContent = error
    })
  },
  forgot() {
    const email = field("Email", {type: "email", autocomplete: "email"})
    gate("Reset your password", [email, el("button", {className: "main"}, "Send reset link")], async () => {
      await api("/api/auth/request-password-reset", {email: email.input.value})
      show(el("h1", {}, "Check your email"), el("p", {}, "If that address has an account, a reset link is on its way. Nothing arrived? Ask the owner of this Watchcloud to make you a reset link."), el("a", {href: "#/", className: "main"}, "Back to sign in"))
    })
  },
  reset(token) {
    const password = field("New password", {type: "password", autocomplete: "new-password", minLength: 10}, "At least 10 characters")
    gate("Choose a new password", [password, el("button", {className: "main"}, "Save password")], async () => {
      await api("/api/auth/reset-password", {token, newPassword: password.input.value})
      location.hash = "#/"
    })
  },
  room(id) {
    // A tap is needed anyway: browsers refuse to start video with sound without one.
    frame(false)
    const name = el("input", {required: true, maxLength: 30, value: store.get("name") ?? "", autocomplete: "nickname"})
    const mine = el("div", {}), fill = () => mine.replaceChildren(seat(name.value))
    name.oninput = fill; fill()
    const form = el("form", {className: "gate"}, el("h1", {}, "Your seat is saved"), el("label", {}, "Your name", name), el("button", {className: "main"}, "Join the room"))
    form.onsubmit = e => { e.preventDefault(); store.set("name", name.value); joinRoom(id, name.value).catch(playerFail) }
    show(form, el("div", {className: "seats", ariaHidden: "true"}, seat(), seat(), mine, seat(), seat()))
  },
}

// ---------- accounts
const PUBLIC = ["room", "invite", "forgot", "reset"]
function field(label, props, hint) {
  const input = el("input", {required: true, ...props})
  return Object.assign(el("label", {}, label, input, ...(hint ? [el("small", {}, hint)] : [])), {input})
}
// A page with one form on it, for people who aren't signed in.
function gate(title, kids, submit, note = el("p", {className: "bad", role: "alert"}), ...after) {
  frame(false)
  const form = el("form", {className: "gate"}, el("h1", {}, title), ...kids, note)
  form.onsubmit = async e => {
    e.preventDefault(); note.textContent = ""; e.submitter.disabled = true
    try { await submit() } catch (err) { note.textContent = err.message }
    e.submitter.disabled = false
  }
  show(form, ...after)
  return note
}
async function toGoogle(path, callbackURL) {
  location.href = (await api(path, {provider: "google", callbackURL, errorCallbackURL: "/", disableRedirect: true})).url
}
// The first thing people see: one big button for each way in. With only email set up, that is just the form.
async function welcome(title, lead, form, error = "") {
  frame(false)
  const can = await api("/api/auth/options").catch(() => ({}))
  if (can.setup) return setup(can.setup)
  if (!can.google) return form(error, [])
  const note = el("p", {className: "bad", role: "alert"}, error)
  const again = () => welcome(title, lead, form)
  show(el("div", {className: "seats", ariaHidden: "true"}, seat(), seat(), seat(), seat(), seat()), el("div", {className: "gate ways"}, el("h1", {}, title), el("p", {}, lead),
    el("button", {className: "white", onclick: () => toGoogle("/api/auth/sign-in/social", "/").catch(e => { note.textContent = e.message })}, "Continue with Google"),
    el("button", {className: "main", onclick: () => form("", [el("button", {type: "button", onclick: again}, "Other ways to sign in")])}, icon("mail"), "Continue with email"), note))
}
// Google sends people back with ?error=… when signing in didn't work.
function socialError() {
  const code = new URLSearchParams(location.search).get("error")
  if (!code) return ""
  history.replaceState(null, "", "/" + location.hash)
  if (code === "account_not_linked") return "That email already has an account. Sign in with your password, then connect it under Account."
  return code === "access_denied" ? "Sign-in was cancelled." : "That didn't work. If you're new here, open your invite link first, then try again."
}
async function setup(state) {
  if (state === "closed") return show(el("h1", {}, "Restart to set up"), el("p", {}, "For safety, a new Watchcloud can only be claimed in its first hour. Restart it, then open this page again."))
  const [name, email, password] = accountFields()
  gate("Set up Watchcloud", [el("p", {className: "dim"}, "This account will own this Watchcloud. You'll add your servers next."), name, email, password, el("button", {className: "main"}, "Create owner account")], async () => {
    await api("/api/auth/setup", {address: location.origin})
    await signUp(name, email, password)
  })
}
const accountFields = () => [field("Username", {autocomplete: "username", minLength: 3, maxLength: 30, pattern: "[A-Za-z0-9_.]+", title: "Letters, numbers, dots and underscores"}),
  field("Email", {type: "email", autocomplete: "email"}), field("Password", {type: "password", autocomplete: "new-password", minLength: 10}, "At least 10 characters")]
async function signUp(name, email, password) {
  const username = name.input.value
  await api("/api/auth/sign-up/email", {name: username, username, email: email.input.value, password: password.input.value})
  location.hash === "#/" || !location.hash ? route() : location.hash = "#/"
}
function login() {
  return welcome("Watchcloud", "Sign in to start watching.", (error, back) => {
    const who = field("Username or email", {autocomplete: "username"}), password = field("Password", {type: "password", autocomplete: "current-password"})
    gate("Sign in", [who, password, el("button", {className: "main"}, "Sign in"), ...back], async () => {
      const id = who.input.value.trim(), kind = id.includes("@") ? "email" : "username"
      await api("/api/auth/sign-in/" + kind, {[kind]: id, password: password.input.value})
      route()
    }, undefined, el("p", {}, el("a", {href: "#/forgot", className: "quiet"}, "Forgot your password?"))).textContent = error
  }, socialError())
}
function peopleList(first) {
  const name = el("input", {placeholder: "Who is it for?", ariaLabel: "Who is the invite for?", required: true, maxLength: 60})
  const link = el("p", {role: "status"}), list = el("ul", {className: "people"})
  const draw = d => {
    if (d.link) link.replaceChildren("Send this link. It works once, for 7 days: ", el("code", {}, d.link))
    if (d.reset) link.replaceChildren(`Send this to ${d.name}. It lets them choose a new password, for 1 hour: `, el("code", {}, d.reset))
    list.replaceChildren(...d.people.map(p => person(p.name, p.role === "owner" ? "Owner" : p.email, p.role !== "owner" && [["Reset password", {reset: p.id}], ["Remove", {remove: p.id}]])),
      ...d.invites.map(i => person(i.note, "Invited", [["Cancel invite", {cancel: i.id}]])))
  }
  const change = body => api("/api/people", body).then(draw).catch(e => { link.textContent = e.message })
  const person = (who, about, acts) => el("li", {}, seat(who), facts(about), ...(acts || []).map(([label, body]) =>
    el("button", {onclick: () => (label !== "Remove" || confirm(`Remove ${who}? They will be signed out and need a new invite.`)) && change(body)}, label)))
  const form = el("form", {className: "acts"}, name, el("button", {}, "Create invite"))
  form.onsubmit = e => { e.preventDefault(); change({invite: name.value}); name.value = "" }
  draw(first)
  return el("section", {}, el("h2", {}, "People"), list, form, link)
}

// ---------- media servers
const KINDS = {plex: ["Plex", "Approve Watchcloud on Plex's own site."], jellyfin: ["Jellyfin", "Use the username and password from your Jellyfin server."],
  emby: ["Emby", "Use the username and password from your Emby server."], silo: ["Silo", "Use the username and password from your Silo server."]}
async function serverList(everyone) {
  const list = el("ul", {className: "people"}), note = el("p", {className: "bad", role: "alert"})
  const change = body => api("/api/connections", body).then(draw).catch(e => { note.textContent = e.message })
  const draw = d => list.replaceChildren(...d.connections.map(c => {
    const kind = KINDS[c.type][0], who = everyone && c.mine ? [sharing(c)] : []
    const drop = c.mine ? [el("button", {onclick: () => confirm(`Disconnect ${c.name}?`) && change({remove: c.id})}, "Disconnect")] : []
    return el("li", {}, el("i", {className: "badge"}, kind[0]), el("div", {}, el("b", {}, c.name), facts(kind, c.mine ? c.account : "Shared with you"), ...who), ...drop)
  }))
  const sharing = c => {
    const others = everyone.filter(p => p.role !== "owner"), all = c.shared.includes("*")
    const tick = (id, label, off) => el("label", {className: "tick"}, el("input", {type: "checkbox", value: id, checked: off || c.shared.includes(id), disabled: off}), label)
    const boxes = el("fieldset", {}, el("legend", {}, "Who else can watch from it?"), tick("*", "Everyone I invite"), ...others.map(p => tick(p.id, p.name, all)))
    boxes.onchange = e => change({share: c.id, with: e.target.value === "*" ? (e.target.checked ? ["*"] : []) : [...boxes.querySelectorAll("input:checked")].map(b => b.value)})
    return boxes
  }
  draw(await api("/api/connections"))
  return el("section", {}, el("h2", {}, "Media servers"), list, note, el("div", {className: "acts"}, el("a", {href: "#/connect", className: "main"}, "Add a server")))
}
// A titled form inside a signed-in page.
function panel(title, about, kids, label, submit) {
  const note = el("p", {role: "status"}), button = el("button", {className: "main"}, label)
  const form = el("form", {className: "panel"}, el("h2", {}, title), ...(about ? [el("p", {className: "dim"}, ...[about].flat())] : []), ...kids, el("div", {className: "acts"}, button), note)
  form.onsubmit = async e => {
    e.preventDefault(); button.disabled = true; note.className = ""; note.textContent = "Checking…"
    try { note.textContent = await submit() || "" } catch (err) { note.className = "bad"; note.textContent = err.message }
    button.disabled = false
  }
  return form
}
function connectForm(kind) {
  if (!KINDS[kind]) return route(location.hash = "#/connect")
  const [name] = KINDS[kind]
  const address = field("Server address", {placeholder: "192.168.1.20:8096", autocapitalize: "none", inputMode: "url"}, kind === "silo" ? "The port Silo uses for Jellyfin apps, 8096 unless you changed it" : "The address you open it at in a browser")
  const who = field("Username", {autocapitalize: "none", autocomplete: "off"}), password = field("Password", {type: "password", autocomplete: "off", required: false}, "Used once to sign in. Watchcloud doesn't keep it.")
  show(el("h1", {}, `Connect to ${name}`), panel("Sign in", "", [address, who, password], "Connect", async () => {
    await api("/api/connect", {type: kind, address: address.input.value, username: who.input.value, password: password.input.value})
    location.hash = "#/"
  }))
}
async function startPlex() {
  const {key, client, code} = await api("/api/connect/plex", {})
  const back = `${location.origin}/?plex=${key}`
  history.replaceState(null, "", "/#/connect")   // so Back from Plex doesn't start over
  location.href = "https://app.plex.tv/auth#?" + new URLSearchParams({clientID: client, code, "context[device][product]": "Watchcloud", forwardUrl: back})
}
async function pickPlex(key) {
  let d
  for (let tries = 0; tries < 5; tries++) {   // Plex can take a moment to pass the approval on
    d = await api("/api/connect/plex/" + encodeURIComponent(key))
    if (d.approved) break
    await new Promise(r => setTimeout(r, 1000))
  }
  const again = el("a", {href: "#/connect/plex", className: "main"}, "Try again")
  if (!d.approved) return () => show(el("h1", {}, "Plex didn't approve"), el("p", {}, "Sign in on Plex's site and allow Watchcloud."), again)
  if (!d.servers.length) return () => show(el("h1", {}, "No Plex servers"), el("p", {}, "That Plex account has no servers of its own and none shared with it."), again)
  const note = el("p", {role: "status"})
  const pick = async (s, link) => {
    note.className = ""; note.textContent = `Looking for ${s.name}…`
    try { await api("/api/connect", {type: "plex", key, server: s.id}); location.hash = "#/" } catch (e) { note.className = "bad"; note.textContent = e.message }
  }
  return () => show(el("h1", {}, "Choose a Plex server"), el("div", {className: "choices"}, ...d.servers.map(s => el("button", {onclick: () => pick(s)}, el("i", {}, s.name[0].toUpperCase()), el("b", {}, s.name), el("small", {}, s.owned ? "Your server" : "Shared with you")))), note)
}

// ---------- settings, for the owner
function settingsPage(s) {
  const save = async (body, said) => { settingsPage(await api("/api/settings", body)); $("saved").textContent = said }
  const here = location.origin, secure = here.startsWith("https:")
  const id = field("Client ID", {value: s.google?.id ?? "", autocomplete: "off"}), key = field("Client secret", {type: "password", autocomplete: "off", required: !s.google, placeholder: s.google ? "Saved" : ""})
  const host = field("Mail server", {value: s.mail?.host ?? "", placeholder: "smtp.example.com"}), port = field("Port", {type: "number", min: 1, max: 65535, value: s.mail?.port ?? 465})
  const user = field("Username", {value: s.mail?.username ?? "", required: false, autocomplete: "off"}), pass = field("Password", {type: "password", autocomplete: "off", required: false, placeholder: s.mail ? "Saved" : ""})
  const from = field("Send from", {type: "email", value: s.mail?.from ?? ""})
  const off = (what, label) => el("button", {type: "button", onclick: () => save({[what]: null}, "Turned off.").catch(fail)}, label)
  const google = panel("Google sign-in", ["In the Google Cloud console, make an OAuth client of type Web with this redirect address: ", el("code", {}, `${s.address}/api/auth/callback/google`)], [id, key], "Save", () => save({google: {id: id.input.value, secret: key.input.value}}, "Google sign-in is on."))
  const mail = panel("Email", "Sends password resets. Without it, you can make reset links under People.", [host, port, user, pass, from], "Save",
    () => save({mail: {host: host.input.value, port: +port.input.value, username: user.input.value, password: pass.input.value, from: from.input.value}}, "Email is on."))
  if (s.google) google.querySelector(".acts").append(off("google", "Turn off"))
  if (s.mail) mail.querySelector(".acts").append(off("mail", "Turn off"))
  if (!s.address.startsWith("https:")) google.querySelector(".dim").append(" Google only accepts https addresses, so open Watchcloud at one and make it the main address first.")
  show(el("h1", {}, "Settings"), el("p", {id: "saved", role: "status"}), el("section", {className: "panel"}, el("h2", {}, "Main address"), el("p", {}, el("code", {}, s.address)),
    el("p", {className: "dim"}, "Used in invite links and for Google. To change it, open Watchcloud at the new address and come back here."),
    ...(here === s.address ? [] : s.fixed ? [el("p", {className: "dim"}, "It's fixed by the PUBLIC_URL setting where Watchcloud runs.")]
      : [el("button", {onclick: () => (!secure || confirm(`Use ${here}? Signing in at plain http addresses will stop working.`)) && save({address: here}, "Main address changed. You may need to sign in again.").catch(fail)}, `Use ${here}`)])), google, mail)
}
const fail = e => e.status === 401 ? login() : show(el("p", {className: "bad", role: "alert"}, e.message), el("button", {onclick: route}, "Try again"))

const frame = on => { document.body.className = on ? "in" : ""; $("side").hidden = $("top").hidden = !on }
let visit = 0
async function route() {
  const plex = new URLSearchParams(location.search).get("plex")   // back from Plex's site
  if (plex) history.replaceState(null, "", "/#/connect/plex/" + encodeURIComponent(plex))
  const mine = ++visit, [name = "", ...args] = location.hash.slice(2).split("/").map(decodeURIComponent)
  closePlayer()
  if (PUBLIC.includes(name)) return pages[name](...args)
  show(el("p", {className: "loading"}, "Loading…"))
  try {
    if (!home && name) await loadHome()
    const render = await (pages[name] ?? pages[""])(...args)
    if (name === "connect" && args[0] === "plex" && !args[1]) return   // on the way to Plex
    if (mine !== visit) return   // the person already moved on
    frame(true); render()
    for (const a of $("side").children) a.getAttribute("href") === (location.hash || "#/") ? a.setAttribute("aria-current", "page") : a.removeAttribute("aria-current")
    scrollTo(0, 0)
  } catch (e) { if (mine === visit) fail(e) }
}

// ---------- player
let hls, play, room, pinger, session = 0
async function openPlayer(title, source, start = 0) {
  closePlayer()
  const mine = session
  $("player").hidden = false; $("what").textContent = title; $("people").textContent = "Starting…"
  const p = await api(source.room ? "/api/room/play" : "/api/play", source)
  if (mine !== session) return void api("/api/stop/" + p.play, {}).catch(() => {})
  play = p.play
  if (p.hls && window.Hls?.isSupported()) {
    hls = new Hls({startPosition: start, manifestLoadingTimeOut: 60000, fragLoadingTimeOut: 60000})
    let retries = 3
    hls.on(Hls.Events.ERROR, (_, e) => {
      if (!e.fatal) return
      if (!retries--) return playerFail(Error("The video stopped loading. Go back and try again."))
      e.type === Hls.ErrorTypes.MEDIA_ERROR ? hls.recoverMediaError() : hls.startLoad()
    })
    hls.loadSource(p.url); hls.attachMedia(video)
  } else { video.src = p.url; video.addEventListener("loadedmetadata", () => { if (start) video.currentTime = start }, {once: true}) }
  pinger = setInterval(() => api("/api/ping/" + play, {}).catch(() => {}), 30000)
  if (!room) { $("people").textContent = ""; video.play().catch(() => {}) }
}
function closePlayer() {
  session++
  clearInterval(pinger); clearTimeout(room?.timer); room = null
  hls?.destroy(); hls = null
  video.removeAttribute("src"); video.load(); video.playbackRate = 1
  if (play) fetch("/api/stop/" + play, {method: "POST", keepalive: true}).catch(() => {})
  play = null; $("player").hidden = true; $("share").hidden = true; $("seats").replaceChildren()
}
const playerFail = e => { $("people").textContent = e.message }
video.addEventListener("error", () => { if (play && !hls) playerFail(Error("This browser can't play the video.")) })
$("close").onclick = () => room ? (location.hash = "#/") : closePlayer()
addEventListener("pagehide", closePlayer)
addEventListener("pageshow", e => { if (e.persisted) route() })

// ---------- watch together
const now = r => r.pos + (r.playing ? (performance.now() - r.at) / 1000 : 0)
async function joinRoom(id, name) {
  const member = crypto.getRandomValues(new Uint32Array(3)).join("")
  const ask = {room: id, member, name}
  const first = await api("/api/room", ask)
  const opening = openPlayer(first.title, {room: id}, first.pos)
  const mine = session
  room = {...first, ask, sent: 0, at: performance.now(), jumped: 0}
  $("share").hidden = false
  await opening
  if (mine === session) sync()
}
// Every reply carries where the room is now; half the round trip is added back.
// shortcut: checks once a second, so a pause can reach others up to a second late; use a push connection if that annoys anyone
async function sync(set) {
  const r = room
  if (!r) return
  clearTimeout(r.timer)
  const n = ++r.sent, began = performance.now()
  try {
    const d = await api("/api/room", {...r.ask, set})
    if (r !== room || n !== r.sent) return   // left, or a newer change is on its way
    const done = performance.now()
    Object.assign(r, d, {at: done - (d.playing ? (done - began) / 2 : 0)})
    $("people").textContent = `${d.members.length} watching`
    const names = d.members.join("\n")
    if (names !== r.names) { r.names = names; $("seats").replaceChildren(...d.members.map(n => seat(n))) }
    follow()
  } catch (e) {
    if (r !== room || n !== r.sent) return
    if (e.status === 404) return playerFail(Error("This room has ended."))
    $("people").textContent = "Reconnecting…"
  }
  r.timer = setTimeout(sync, 1000)
}
function follow() {
  if (video.readyState < 1 || video.seeking) return
  const target = Math.min(now(room), (video.duration || Infinity) - .1), off = target - video.currentTime
  // Conversions need time after a jump, so jump at most every 8 seconds and close small gaps by speed.
  if (Math.abs(off) > (room.playing ? 2 : .5) && performance.now() - room.jumped > (room.playing ? 8000 : 0)) { room.jumped = performance.now(); video.currentTime = target }
  video.playbackRate = room.playing && Math.abs(off) > .3 && Math.abs(off) <= 2 ? (off > 0 ? 1.06 : .94) : 1
  if (room.playing && video.paused && !video.ended) video.play().catch(() => { $("people").textContent = "Tap the video to join in" })
  if (!room.playing && !video.paused) video.pause()
}
// Only a real difference from the room is the person's doing; following the room also fires these events.
function changed(e) {
  if (!room || document.hidden || video.ended || video.readyState < 1) return
  const playing = !video.paused, jumped = e.type === "seeked" && Math.abs(video.currentTime - now(room)) > 2 && performance.now() - room.jumped > 1500
  if (playing === room.playing && !jumped) return
  Object.assign(room, {playing, pos: video.currentTime, at: performance.now()})
  sync({playing, pos: video.currentTime})
}
for (const e of ["play", "pause", "seeked"]) video.addEventListener(e, changed)
$("share").onclick = async () => {
  if (navigator.share) return navigator.share({title: "Watch together", url: location.href}).catch(() => {})
  try { await navigator.clipboard.writeText(location.href); $("share").textContent = "Link copied" } catch { prompt("Send this link", location.href) }
}

const resize = px => document.documentElement.style.setProperty("--poster", px + "px")
$("size").value = store.get("poster") ?? (innerWidth < 700 ? 116 : 164); resize($("size").value)
$("size").oninput = e => { resize(e.target.value); store.set("poster", e.target.value) }
$("search").onsubmit = e => { e.preventDefault(); const q = e.target.q.value.trim(); if (q) location.hash = "#/search/" + encodeURIComponent(q) }
addEventListener("hashchange", route)
route()
