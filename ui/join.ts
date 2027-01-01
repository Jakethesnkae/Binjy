// The page on app.mizly.org that AniList sends people back to. It stands alone, without the rest of Mizly, and is in a block because all files share their names.
{
  const at = document.querySelector("#joining .gate")
  const say = (title: string, text: string, ...more: Node[]) => {
    const h = document.createElement("h1"), p = document.createElement("p")
    h.textContent = title; p.textContent = text; at!.replaceChildren(h, p, ...more)
  }
  const button = (text: string, onclick: () => void) => Object.assign(document.createElement("button"), {className: "main", textContent: text, onclick})
  const readCode = (text: string) => { const t = text.toUpperCase().replace(/[^A-Z2-7]/g, ""); return t.length === 8 ? t.slice(0, 4) + "-" + t.slice(4) : "" }
  const ask = (code: string) => {
    const shown = Object.assign(document.createElement("p"), {className: "code", textContent: code})
    say("Connect AniList to Mizly?", "Only go on if you see this same code in your own Mizly right now. If someone sent you this link, close the page: they would get into your AniList account.", shown, button("It's the same. Go to AniList", async () => {
      const {id} = await fetch("/api/join").then(r => r.json()).catch(() => ({})) as {id?: string}
      if (!id) return say("AniList isn't ready yet", "Try again in a moment.")
      sessionStorage.setItem("join", code)
      location.href = "https://anilist.co/api/v2/oauth/authorize?" + new URLSearchParams({client_id: id, response_type: "token"})
    }))
  }
  const back = async () => {
    const got = new URLSearchParams(location.hash.slice(1)), token = got.get("access_token"), code = sessionStorage.getItem("join")
    history.replaceState(null, "", "/connected")   // the sign-in doesn't stay in the address
    sessionStorage.removeItem("join")
    if (!token || !code) return say("That didn't work", "Start again in Mizly.")
    const r = await fetch("/api/join/" + code, {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify({token, lasts: Number(got.get("expires_in")) || 0})}).catch(() => null)
    const d = await r?.json().catch(() => null) as {error?: string} | null
    r?.ok ? say("AniList is connected", "Go back to Mizly. You can close this page.") : say("That didn't work", d?.error ?? "Start again in Mizly.")
  }
  if (at) {
    const code = readCode(decodeURIComponent(location.pathname.split("/")[2] ?? ""))
    if (location.pathname === "/connected") void back()
    else if (code) ask(code)
    else {
      const field = Object.assign(document.createElement("input"), {autocomplete: "off", autocapitalize: "characters", ariaLabel: "Code"})
      say("Connect AniList to Mizly", "Enter the code that Mizly shows.", field, button("Continue", () => { const typed = readCode(field.value); typed ? ask(typed) : field.focus() }))
    }
  }
}
