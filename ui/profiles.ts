// Several people on one device, inside the apps: who is watching, their PINs, and people from a Plex Home.
type Profile = {id: string, name: string, pin: boolean, now: boolean, parent?: boolean, kids?: number}   // parent: takes the PIN that a parent chose
type Profiles = {parent?: boolean, locked: boolean, profiles: Profile[], known: {type: ServerType, name: string, address: string}[]}
const profiles = () => api<Profiles>("/api/profiles")
const nameOf = (p: Profile) => p.name || "Me"
/** The app goes on as someone else, so nothing of the one before may stay. */
function goOn() { forgetHome(); me = undefined; dropPrefs(); /^#\/(party\/.+)?$/.test(location.hash) ? route() : location.hash = "#/" }   // a link to a room still leads there

/** Shows who is watching. Gives false when there's nobody to choose from. `back` is for someone who is in already, and may change their mind. */
async function chooseProfile(back = false) {
  const all = await profiles()
  if (!all.locked && !back) return false
  api("/api/opened", {}).catch(() => {})   // these pages work
  frame(false)
  const enter = (p: Profile, pin?: string) => api("/api/profiles/open", {id: p.id, pin}).then(goOn)
  show(el("div", {className: "gate profiles"}, logo(), el("h1", {}, "Who's watching?"), el("div", {className: "faces"}, ...all.profiles.map(p => el("button", {type: "button", onclick: () => {
    if (p.now) return goOn()
    p.pin ? askPIN(p, pin => enter(p, pin), () => chooseProfile(back)) : enter(p).catch(e => toast(reason(e)))
  }}, avatar(nameOf(p)), el("b", {}, nameOf(p)), ...(p.kids || p.pin ? [el("small", {}, p.kids ? "Kids" : "PIN")] : [])))), ...(back ? [el("button", {type: "button", onclick: route}, "Back")] : [])))
  main.querySelector<HTMLElement>(".faces button")?.focus()
  return true
}
/** Number keys on the screen, so a remote can do it too. */
function askPIN(p: Profile, enter: (pin: string) => Promise<unknown>, back: () => unknown) {
  let pin = "", busy = false
  const dots = el("p", {className: "dots-pin", role: "status"}), says = el("p", {className: "bad", role: "alert"})
  const draw = () => { dots.textContent = "●".repeat(pin.length) + "○".repeat(4 - pin.length); dots.ariaLabel = `${pin.length} of 4 digits` }
  const press = async (key: string) => {
    if (busy) return
    says.textContent = ""; pin = key === "Backspace" ? pin.slice(0, -1) : (pin + key).slice(0, 4); draw()
    if (pin.length < 4) return
    busy = true
    try { await enter(pin) } catch (e) { says.textContent = reason(e); pin = ""; draw() }
    busy = false
  }
  const key = (k: string) => el("button", {type: "button", onclick: () => press(k)}, k)
  const box: HTMLElement = el("div", {className: "gate profiles"}, avatar(nameOf(p)), el("h1", {}, nameOf(p)), ...(p.parent ? [el("p", {}, "Enter the parent's PIN")] : []), dots, el("div", {className: "keypad"}, ...[..."123456789"].map(key), el("button", {type: "button", ariaLabel: "Back", onclick: back}, icon("back")), key("0"), el("button", {type: "button", ariaLabel: "Delete", onclick: () => press("Backspace")}, icon("close"))), says,
    ...(p.id && !p.parent && !p.kids ? [sureButton("Forgot the PIN?", "Tap again to remove this profile", () => api("/api/profiles/remove", {id: p.id}).then(goOn, () => { says.textContent = "Only from the start of the app: close it, open it again and choose this there" })), el("small", {}, "Removing it only signs this device out. What was watched stays on the servers.")] : []))
  const typed = (e: KeyboardEvent) => { if (!box.isConnected) return removeEventListener("keydown", typed); if (/^\d$|^Backspace$/.test(e.key)) { e.preventDefault(); press(e.key) } }
  addEventListener("keydown", typed)
  draw(); show(box); box.querySelector<HTMLElement>(".keypad button")!.focus()
}
/** On the first page of a new profile: servers that somebody else here uses, and the way back to them. */
const othersHere = (p: Profiles) => [...(p.known.length ? [el("small", {}, "or one that's used here already"), ...p.known.map(k => el("a", {className: "plain", href: `#/connect/${k.type}/${encodeURIComponent(k.address)}`}, badge(k.type), k.name))] : []),
  ...(p.profiles.length > 1 ? [el("a", {className: "quiet", href: "#/", onclick: e => { e.preventDefault(); chooseProfile(true) }}, "Choose another profile")] : [])]

const AGES: [number, string][] = [[7, "Up to 7: G, TV-Y7"], [10, "Up to 10: also PG"], [14, "Up to 14: also PG-13, TV-14"]]
/** All a child sees of the settings: the way to somebody else's profile, and for a parent the way out. */
async function kidsPage() {
  const all = await profiles(), mine = all.profiles.find(p => p.now)!
  const off: Profile = {...mine, id: "", parent: true, name: "Turn off kids mode"}
  return () => show(el("h1", {}, "Profiles"), group(
    ...(all.profiles.length > 1 ? [line({lead: pic("people"), title: "Switch profile", sub: all.profiles.filter(p => !p.now).map(nameOf).join(", "), onclick: () => chooseProfile(true)})] : []),
    line({lead: pic("lock"), title: "Turn off kids mode", sub: "Requires the parent's PIN", onclick: () => askPIN(off, pin => api("/api/profiles/kids", {age: 0, pin}).then(goOn), () => { frame(true); route() })})))
}
const pinField = (hint: string) => field("PIN", {type: "password", inputMode: "numeric", maxLength: 4, pattern: "\\d{4}", autocomplete: "off", required: false}, hint)
SETTINGS.profiles = async () => {
  const back = backFromPlex("settings/profiles"), all = await profiles(), mine = all.profiles.find(p => p.now)!, top = bar("Profiles", "#/settings")
  if (back?.key) return fromPlexHome(back.key, all)
  const edit = () => {
    const name = field("Name", {value: mine.name, maxLength: 30}), pin = pinField(mine.pin ? "Leave it empty to keep the one you have" : "4 digits. Leave it empty for none")
    const save = (code?: string) => api("/api/profiles/edit", {name: name.input.value, pin: code}).then(() => { box.close(); return loadMe().then(route) })
    const box = sheet("Your profile", form([name, pin], "Save", () => save(pin.input.value || undefined)), ...(mine.pin ? [el("button", {type: "button", onclick: () => save("").catch(e => toast(reason(e)))}, "Turn off the PIN")] : []),
      sureButton("Remove this profile", "Tap again to remove it", () => api("/api/profiles/remove", {id: mine.id}).then(() => { box.close(); goOn() })))
  }
  const add = () => {
    const name = field("Name", {maxLength: 30}), pin = pinField("4 digits, if nobody else should get in. Leave it empty for none")
    const box = sheet("Add a profile", el("p", {}, "They connect their own servers next, with their own sign-in. That's what keeps their place apart from yours."), form([name, pin], "Add", async () => { await api("/api/profiles/add", {name: name.input.value, pin: pin.input.value}); box.close(); goOn() }))
  }
  const kids = () => {
    const age = el("select", {className: "set", ariaLabel: "Shows titles rated for"}, ...AGES.map(([n, text]) => el("option", {value: n}, text))), pin = pinField(all.parent ? "The one you chose for kids mode before" : "4 digits that your child doesn't know. It's needed to leave this profile")
    pin.input.required = true
    const box = sheet("Kids mode", el("p", {}, `Makes ${mine.name || "this"} a child's profile. It only shows what's rated for the age you choose. Titles without a rating stay hidden, and so do settings, requests and watch parties.`),
      form([el("label", {}, "Shows titles rated for", age), pin], "Turn on", async () => { await api("/api/profiles/kids", {age: +age.value, pin: pin.input.value}); box.close(); goOn() }))
  }
  return () => show(top, el("p", {className: "lead"}, "Everyone has their own servers, Continue Watching and settings. With more than one profile, Mizly asks who's watching when it opens."),
    group(line({lead: avatar(nameOf(mine)), title: nameOf(mine), sub: mine.pin ? "This is you, with a PIN" : "This is you", onclick: edit}), ...(all.profiles.length > 1 ? [line({lead: pic("people"), title: "Switch profile", sub: all.profiles.filter(p => !p.now).map(nameOf).join(", "), onclick: () => chooseProfile(true)})] : []),
      ...(all.parent === undefined ? [] : [line({lead: pic("lock"), title: "Kids mode", sub: "Makes this a child's profile", onclick: kids})])),
    group(line({lead: el("i", {className: "badge plain"}, icon("plus")), title: "Add a profile", sub: "With their own sign-in to your servers", onclick: add}),
      line({lead: badge("plex"), title: "Add someone from your Plex Home", sub: "Approve Mizly on Plex's site, then choose who", onclick: () => startPlex({page: "settings/profiles"}).catch(e => toast(reason(e)))})))
}
async function fromPlexHome(key: string, all: Profiles) {
  const {users} = await api<{users: {uuid: string, title: string, protected: boolean}[]}>("/api/profiles/plex/" + encodeURIComponent(key)), top = bar("Your Plex Home", "#/settings/profiles")
  const add = async (id: string, pin?: string) => {
    toast("Looking for their servers…")
    const {failed} = await api<{failed: Record<string, string>}>("/api/profiles/plex", {key, id, pin})
    if (Object.keys(failed).length) toast("Some of their servers didn't answer. Add those under Settings, Media servers")
    goOn()
  }
  return () => show(top, el("p", {className: "lead"}, users.length ? "Who do you want to add? Their PIN from Plex is asked for here too." : "Plex says there's nobody in your Plex Home."), group(...users.map(u => {
    const has = all.profiles.some(p => p.name === u.title), who: Profile = {id: "", name: u.title, pin: u.protected, now: false}
    return line({lead: avatar(u.title), title: u.title, sub: has ? "A profile with this name is here already" : u.protected ? "Has a PIN" : "", onclick: () => u.protected ? askPIN(who, pin => add(u.uuid, pin), () => { frame(true); route() }) : add(u.uuid).catch(e => toast(reason(e)))})
  })))
}
