// Talking, faces that float over the film, and voting on what to watch, in rooms on a Mizly server. Rooms with a code run over openwatch.party, which has no words for it.
type Said = {n: number, who: string, text: string, react: boolean, mine: boolean, at: number}
type Hoped = {n: number, title: string, sub: string, kind: Kind, ids: string[] | null, who: string, votes: number, mine: boolean, own: boolean}
const FACES = ["😂", "😮", "❤️", "👏", "😱", "😢"]
let heardUpTo = -1, unread = 0, chatting = false
const mayTalk = () => !!room && !room.club && !!room.is?.talk

const talkLines = el("ol", {className: "lines", ariaLive: "polite", translate: false}), talkWords = el("input", {maxLength: 300, placeholder: "Say something", ariaLabel: "Say something", autocomplete: "off", enterKeyHint: "send"})
const faceRow = () => el("div", {className: "moods"}, ...FACES.map(f => el("button", {type: "button", ariaLabel: `React with ${f}`, onclick: e => { act("react", {text: f}); if (e.detail) (e.currentTarget as HTMLElement).blur() }}, f)))
const talkForm = el("form", {className: "say", onsubmit: e => { e.preventDefault(); const text = talkWords.value.trim(); if (!text) return; talkWords.value = ""; act("say", {text}) }}, talkWords, el("button", {className: "main", ariaLabel: "Send"}, icon("next")))
const talkBox = el("section", {className: "talk", ariaLabel: "Chat"}, talkLines, faceRow(), talkForm)
const floats = el("div", {className: "floats", ariaHidden: "true"}), bubbles = el("div", {className: "bubbles", ariaHidden: "true", translate: false})
box.append(floats, bubbles)
for (const e of ["keydown", "keyup"] as const) talkBox.addEventListener(e, e => { if ((e as KeyboardEvent).key !== "Escape") e.stopPropagation() })   // typing isn't meant for the player

/** Puts the chat where it belongs now: in the lobby, or beside the film. */
function placeTalk() {
  const may = mayTalk(), inPlayer = !box.hidden
  $("chat").hidden = !may || !inPlayer
  if (!may) { talkBox.remove(); floats.replaceChildren(); bubbles.replaceChildren(); chatting = false; box.classList.remove("chatting"); return }
  const to = inPlayer ? box : main.querySelector(".lobby + .crowd")
  if (to && talkBox.parentElement !== to) { const typing = document.activeElement === talkWords; to.append(talkBox); talkLines.scrollTop = 1e6; if (typing) talkWords.focus() }
  box.classList.toggle("chatting", chatting && inPlayer)
  const b = $("chat"); b.replaceChildren(icon("chat"), ...(unread && !chatting ? [el("span", {}, String(unread))] : [])); b.ariaLabel = b.title = chatting ? "Close the chat" : unread ? `Chat, ${unread} new` : "Chat"; b.ariaPressed = String(chatting)
}
$("chat").onclick = () => { chatting = !chatting; unread = 0; placeTalk(); if (chatting) { talkLines.scrollTop = 1e6; if (!TV) talkWords.focus() } }
function heardTalk() {
  const talk = room?.is?.talk
  if (!talk) return placeTalk()
  const first = heardUpTo < 0, fresh = talk.filter(s => s.n > heardUpTo), words = talk.filter(s => !s.react)
  if (fresh.length) heardUpTo = fresh.at(-1)!.n
  if (fresh.some(s => !s.react) || !talkLines.children.length && words.length || first) {
    const down = talkLines.scrollHeight - talkLines.scrollTop - talkLines.clientHeight < 60
    talkLines.replaceChildren(...(words.length ? words.map(s => el("li", {className: s.mine ? "mine" : ""}, ...(s.mine ? [] : [el("b", {}, s.who)]), el("span", {}, s.text))) : [el("li", {className: "none"}, "Nobody has said anything yet")]))
    if (down || fresh.some(s => s.mine)) talkLines.scrollTop = 1e6
  }
  if (!first) for (const s of fresh) {
    if (s.react) float(s.text)
    else if (!box.hidden && !chatting && !s.mine) { unread++; const b = el("p", {}, el("b", {}, s.who), " ", s.text); bubbles.append(b); while (bubbles.children.length > 3) bubbles.firstChild!.remove(); setTimeout(() => b.remove(), 6000) }
  }
  placeTalk()
}
function float(face: string) {
  const f = el("span", {style: `--x:${8 + Math.random() * 30}%;--turn:${Math.random() * 30 - 15}deg`}, face)
  ;(box.hidden ? main.querySelector(".lobby") ?? floats : floats).append(f); f.classList.add("face"); setTimeout(() => f.remove(), 3200)
}
const forgetTalk = () => { heardUpTo = -1; unread = 0; talkLines.replaceChildren(); talkWords.value = ""; placeTalk() }

// ---------- what shall we watch? Anyone suggests something from their own servers, and the host's pick decides
const wishBox = el("section", {className: "wishes", ariaLabel: "Vote on what to watch"})
let drawnWishes = ""
function drawWishes() {
  const is = room?.is, crowd = main.querySelector(".lobby + .crowd")
  if (!is?.wishes || is.started || !crowd || !mayTalk()) return wishBox.remove()
  if (wishBox.parentElement !== crowd) crowd.prepend(wishBox)
  const key = JSON.stringify([is.wishes, is.host])
  if (key === drawnWishes && wishBox.children.length) return
  drawnWishes = key
  const most = Math.max(...is.wishes.map(w => w.votes)), focus = (document.activeElement as HTMLElement | null)?.dataset.wish
  wishBox.replaceChildren(el("h2", {}, "What shall we watch?"), ...(is.wishes.length ? [group(...[...is.wishes].sort((a, b) => b.votes - a.votes).map(w => {
    const vote = el("button", {type: "button", className: w.mine ? "main" : "", ariaPressed: String(w.mine), onclick: () => act("vote", {n: w.n, on: !w.mine})}, icon("up"), String(w.votes)); vote.dataset.wish = String(w.n); vote.ariaLabel = `Vote for ${w.title}, ${plural(w.votes, "vote", "votes")}`
    return el("div", {className: w.votes === most && most > 1 ? "most" : ""}, el("span", {}, el("b", {}, w.title), el("small", {}, [w.sub, `from ${w.who}`].filter(Boolean).join(", "))), vote,
      ...(is.host ? [el("button", {type: "button", onclick: () => pickWish(w)}, "Pick")] : []), ...(is.host || w.own ? [round("close", `Take ${w.title} off the list`, () => act("unwish", {n: w.n}))] : []))
  }))] : []), el("button", {type: "button", onclick: suggest}, icon("plus"), "Suggest something"))
  if (focus) wishBox.querySelector<HTMLElement>(`[data-wish="${focus}"]`)?.focus()
}
function suggest() {
  const words = el("input", {type: "search", placeholder: "Movies and shows", ariaLabel: "Search your servers", enterKeyHint: "search"}), found = el("div", {role: "status"})
  let last: AbortController | undefined, wait: number | undefined
  const look = async () => {
    const q = words.value.trim(), mine = new AbortController()
    last?.abort(); last = mine
    if (!q) return found.replaceChildren()
    try {
      await wantHome()
      await searchAll(q, mine.signal, (items, _, done) => found.replaceChildren(items.length ? group(...items.slice(0, 12).map(i => line({lead: el("div", {className: "tiny"}, art(i)), title: i.title, sub: [KIND[i.kind], i.sub].filter(Boolean).join(", "), onclick: () => { box_.close(); act("wish", {title: i.title, sub: i.sub, kind: i.kind, ids: (i.ids ?? []).slice(0, 6)}) }}))) : el("p", {}, done ? "Nothing found on your servers." : "Searching…")))
    } catch (e) { if (!mine.signal.aborted) found.replaceChildren(el("p", {className: "bad"}, reason(e))) }
  }
  words.oninput = () => { clearTimeout(wait); wait = setTimeout(look, 250) }
  const box_ = sheet("Suggest something", el("form", {className: "find", role: "search", onsubmit: e => { e.preventDefault(); void look() }}, icon("search"), words), found)
  words.focus()
}
/** The host has to have it too, because the room plays from the host's server. */
async function pickWish(w: Hoped) {
  try {
    await wantHome()
    const like = {kind: w.kind, title: w.title, sub: w.sub, code: "", ids: w.ids ?? []} as unknown as Card
    const {items} = await api<{items: Card[]}>("/api/search?" + new URLSearchParams({q: w.title})), mine = oneEach(items.filter(isOn)).find(i => sameTitle(i, like))
    if (!mine) return toast(`${w.title} isn't on any of your servers, and the room plays from yours`)
    if (mine.kind === "show") { toast("Choose an episode, then Pick for the room"); location.hash = itemLink(mine); return }
    await pickFor(await getItem(mine.server, mine.id)); void act("unwish", {n: w.n})
  } catch (e) { toast(reason(e)) }
}
