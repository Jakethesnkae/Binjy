// How this Binjy is doing and who is on it, for the owner and the admins they choose.
const size = (bytes: number) => { const n = bytes < 1 ? 0 : Math.min(4, Math.floor(Math.log10(bytes) / 3)); return `${(bytes / 1000 ** n).toFixed(n > 2 ? 1 : 0)} ${["bytes", "KB", "MB", "GB", "TB"][n]}` }
const tile = (value: string | number, label: string) => el("div", {}, el("b", {}, String(value)), el("span", {}, label))

Object.assign(pages, {
  async admin(part = "") {
    if (!isAdmin()) return pages[""]()
    const team = await api<Team>("/api/people")
    if (part === "people") return () => {
      const list = el("div", {className: "group"}), find = el("input", {type: "search", placeholder: "Name or email", ariaLabel: "Find someone"})
      const draw = () => {
        const want = find.value.trim().toLowerCase(), some = team.people.filter(p => (p.name + " " + p.email).toLowerCase().includes(want))
        list.replaceChildren(...(want ? [] : [line({lead: el("i", {className: "badge plain"}, icon("plus")), title: "Invite someone", sub: "Makes a link that works once", onclick: inviteSheet}), ...team.invites.map(inviteLine)]), ...some.slice(0, 100).map(personLine))
        rest.textContent = some.length > 100 ? `And ${some.length - 100} more. Search to find them.` : some.length ? "" : "Nobody by that name."
      }
      const rest = el("p", {className: "lead"})
      find.oninput = draw; draw()
      show(bar("People", "#/admin"), ...(team.people.length > 8 ? [el("label", {className: "find"}, icon("search"), find)] : []), list, rest)
    }
    const [now, set] = await Promise.all([api<Overview>("/api/admin"), api<Settings>("/api/settings")]), week = Date.now() - 7 * 864e5
    const recent = team.people.filter(p => p.seen && +new Date(p.seen) > week).length, fresh = team.people.filter(p => p.joined && +new Date(p.joined) > week).length
    return () => show(el("h1", {}, "Admin"),
      el("div", {className: "tiles"}, tile(team.people.length, team.people.length === 1 ? "account" : "accounts"), tile(recent, "here this week"), tile(fresh, "new this week"), tile(now.watching, "watching now"), tile(now.rooms, now.rooms === 1 ? "watch party" : "watch parties"), tile(size(now.carried), "video through Binjy"), tile(`${now.flow} of ${now.most}`, "Mbps of it now")),
      el("p", {className: "lead"}, `Running since ${new Date(now.since).toLocaleString([], {dateStyle: "medium", timeStyle: "short"})}. Video through Binjy counts from then. Everything else goes straight from people's own servers. It only comes through Binjy for guests without a login of their own, shared servers, and servers a viewer can't reach directly.`),
      group(line({lead: pic("people"), title: "People", sub: plural(team.people.length, "account", "accounts") + (team.invites.length ? `, ${plural(team.invites.length, "invite", "invites")} waiting` : ""), href: "#/admin/people"}),
        line({lead: pic("activity"), title: "Playing on your servers", sub: "Only the ones you connected yourself", href: "#/activity"})),
      el("h2", {}, "This Binjy"), group(...settingLines(set)))
  },
})
