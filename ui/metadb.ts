// MetaDB keeps what someone has watched. Mizly tells it when a title ends, and passes on stars and the watchlist.
SETTINGS.metadb = async () => {
  const has = await api<{id?: string, name?: string, error?: string}>("/api/metadb"), top = bar("MetaDB", "#/settings")
  const about = el("p", {className: "lead"}, "Once you've seen most of a title, MetaDB marks it as watched. Your stars and your watchlist go along too. Mizly only sends, and reads nothing from it.")
  if (has.id) return () => show(top, about, ...(has.error ? [el("p", {className: "bad", role: "alert"}, has.error)] : []), group(line({lead: pic("link"), title: has.name || "MetaDB", sub: "Connected", onclick: () => {
    const box = sheet("MetaDB", el("p", {}, "What's there already stays there."), sureButton("Disconnect", "Tap again to disconnect", () => api("/api/connections", {remove: has.id}).then(() => { box.close(); route() })))
  }})))
  const key = field("API key", {type: "password", autocomplete: "off"}, "On MetaDB under Settings, Imports and apps")
  const says = el("p", {className: "bad", role: "alert"}), done = () => { toast("Connected"); route() }
  const withCode: HTMLElement = el("button", {type: "button", className: "main", onclick: async () => {
    let got: {key: string, code: string, url: string}
    try { got = await api("/api/metadb/code", {}) } catch (e) { says.textContent = reason(e); return }
    const waits = el("p", {role: "status"}, "Waiting for you to allow it there…")
    show(top, el("div", {className: "lobby typed"}, el("p", {}, "Open this address on any device, sign in and enter the code"), el("p", {}, TV ? el("b", {}, got.url.replace(/^https?:\/\//, "")) : el("a", {href: got.url, target: "_blank", rel: "noopener"}, got.url.replace(/^https?:\/\//, ""))), el("p", {className: "code"}, got.code), waits))
    const look = async () => {
      if (!waits.isConnected) return
      try { if ((await api<{approved?: boolean}>("/api/metadb/code/" + got.key)).approved !== false) return done() }
      catch (e) { return waits.replaceWith(el("p", {className: "bad", role: "alert"}, reason(e))) }
      setTimeout(look, 3000)
    }
    setTimeout(look, 3000)
  }}, "Connect with a code")
  return () => show(top, about, el("div", {className: "acts"}, withCode), says, el("h2", {}, "Or with a key"), form([key], "Connect", async () => { await api("/api/metadb", {key: key.input.value}); done() }))
}
