// The top of the front page on a phone: Mizly's name, and a round button for everything that isn't a tab. On anything wider the rail has all of it.
$("you").onclick = () => {
  const {name} = me!, to = (lead: Icon, title: string, href: string) => line({lead: pic(lead), title, href})
  const box: HTMLDialogElement = el("dialog", {className: "yours-menu", ariaLabel: "Your menu", onclick: e => { if (e.target === box) box.close() }, onclose: () => box.remove()},
    el("a", {className: "me-line", href: alone() ? "#/settings/profiles" : "#/settings"}, avatar(name), el("span", {}, el("b", {translate: false}, name), el("small", {}, alone() ? "Switch profile" : me!.email)), icon("next")),
    el("nav", {}, ...(seerr?.id ? [to("plus", "Requests", "#/requests")] : []), to("people", "Watch together", "#/party"), ...(mayKeep && !TV ? [Object.assign(to("download", "Downloads", "#/settings/downloads"), {className: "on-top"})] : []), ...(isAdmin() ? [to("gauge", "Admin", "#/admin")] : [])),
    el("nav", {}, to("settings", "Settings", "#/settings")))
  document.body.append(box); box.showModal()
}
