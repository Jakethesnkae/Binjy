import assert from "node:assert/strict"
import {generateKeyPairSync} from "node:crypto"
import {once} from "node:events"
import {spawnSync} from "node:child_process"
import {copyFileSync, mkdtempSync, readdirSync, readFileSync, statSync, writeFileSync} from "node:fs"
import {tmpdir} from "node:os"
import {join} from "node:path"
import {after, test} from "node:test"

const said = [], log = console.log
console.log = (...a) => said.push(a.join(" "))
const KEY = "internal-key"
Object.assign(process.env, {AUTH_PORT: "0", INTERNAL_KEY: KEY, DATA_DIR: mkdtempSync(join(tmpdir(), "wc-"))})
const {server, keepCopy} = await import("./server.mjs")
if (!server.listening) await once(server, "listening")
const base = `http://127.0.0.1:${server.address().port}`
after(() => { server.close(); console.log = log })

let ip = 0
async function call(path, body, cookies = "") {
  const r = await fetch(base + path, {method: body ? "POST" : "GET", redirect: "manual", body: body && JSON.stringify(body),
    headers: {Origin: "https://watch.example", Cookie: cookies, "X-Client-Ip": `10.0.0.${++ip}`, "X-Site-Host": "watch.example", ...(path.startsWith("/internal/") && {"X-Internal-Key": KEY}), ...(body && {"Content-Type": "application/json"})}})
  const answer = await r.json().catch(() => null)
  return {status: r.status, data: path.startsWith("/internal/") && !path.startsWith("/internal/session") ? answer.data ?? answer : answer, cookies: r.headers.getSetCookie().map(c => c.split(";")[0]).join("; "), set: r.headers.getSetCookie()}
}
const account = (name, extra) => ({name, username: name, email: `${name}@example.com`, password: "a long password", ...extra})
const accept = async link => (await call("/api/auth/invite", {token: link.split("/").pop()})).cookies
let owner, bossId

test("nobody can join without an invite", async () => {
  assert.equal((await call("/api/auth/sign-up/email", account("eve"))).status, 403)
  assert.equal((await call("/api/auth/sign-up/email", account("eve"), "invite=guess")).status, 403)
  assert.equal((await call("/api/auth/invite", {token: "guess"})).status, 404)
})
test("the first visitor becomes the owner, once", async () => {
  assert.equal((await call("/api/auth/options")).data.setup, "open")
  assert.equal((await call("/api/auth/setup", {address: "https://evil.example"})).status, 400)
  const first = (await call("/api/auth/setup", {address: "https://watch.example/x"})).cookies, second = (await call("/api/auth/setup", {address: "https://watch.example"})).cookies
  const joined = await call("/api/auth/sign-up/email", account("jake"), first)
  assert.equal(joined.status, 200, JSON.stringify(joined.data))
  assert.ok(joined.set.every(c => /HttpOnly/i.test(c) && /Secure/i.test(c) && /SameSite=Lax/i.test(c)))
  owner = joined.cookies
  const boss = (await call("/internal/session", null, owner)).data
  assert.equal(boss.role, "owner"); bossId = boss.id
  await call(`/internal/settings?user=${bossId}`, {open: false})   // the tests for invites come first
  for (const c of [first, second]) assert.equal((await call("/api/auth/sign-up/email", account("eve"), c)).status, 403)
  assert.equal((await call("/api/auth/setup", {address: "https://watch.example"})).status, 403)
  assert.equal((await call("/api/auth/options")).data.setup, false)
})
test("only Go can use the internal routes", async () => {
  for (const headers of [{}, {"X-Internal-Key": "guess"}]) assert.equal((await fetch(base + `/internal/people?user=${bossId}`, {headers})).status, 404)
})
test("another site can't sign someone in", async () => {
  const r = await fetch(base + "/api/auth/sign-in/username", {method: "POST", body: JSON.stringify({username: "jake", password: "a long password"}),
    headers: {"Content-Type": "application/json", Origin: "https://evil.example", Cookie: owner, "X-Site-Host": "watch.example", "X-Client-Ip": "10.9.9.9"}})
  assert.equal(r.status, 403)
})
test("username and email both sign in; a wrong password doesn't", async () => {
  assert.equal((await call("/api/auth/sign-in/username", {username: "Jake", password: "a long password"})).status, 200)
  assert.equal((await call("/api/auth/sign-in/email", {email: "jake@example.com", password: "a long password"})).status, 200)
  assert.equal((await call("/api/auth/sign-in/username", {username: "jake", password: "wrong password"})).status, 401)
})
test("members can't make themselves owner, and removal signs them out", async () => {
  const {link} = (await call(`/internal/people?user=${bossId}`, {invite: "Ann"})).data
  const cookies = await accept(link)
  assert.notEqual((await call("/api/auth/sign-up/email", account("ann", {role: "owner"}), cookies)).data?.user?.role, "owner")
  let ann = await call("/api/auth/sign-up/email", account("ann"), cookies)
  if (ann.status !== 200) ann = await call("/api/auth/sign-in/username", {username: "ann", password: "a long password"})
  await call("/api/auth/update-user", {role: "owner"}, ann.cookies)
  const me = (await call("/internal/session", null, ann.cookies)).data
  assert.equal(me.role, "member")
  const left = (await call(`/internal/people?user=${bossId}`, {remove: me.id})).data
  assert.deepEqual(left.people.map(p => p.name), ["jake"])
  assert.equal((await call("/internal/session", null, ann.cookies)).data, null)
  const boss = (await call("/internal/session", null, owner)).data
  assert.equal((await call(`/internal/people?user=${bossId}`, {remove: boss.id})).data.error, "You can't change that account", "the owner can't be removed")
})
test("a cancelled invite stops working", async () => {
  const {link, invites} = (await call(`/internal/people?user=${bossId}`, {invite: "Bob"})).data
  await call(`/internal/people?user=${bossId}`, {cancel: invites.at(-1).id})
  assert.equal((await call("/api/auth/invite", {token: link.split("/").pop()})).status, 404)
})
test("servers are private until the owner shares them, and tokens are stored locked", async () => {
  const boss = (await call("/internal/session", null, owner)).data
  const ann = await call("/api/auth/sign-up/email", account("ann2"), await accept((await call(`/internal/people?user=${bossId}`, {invite: "Ann"})).data.link))
  const her = (await call("/internal/session", null, ann.cookies)).data
  const add = (who, url) => call(`/internal/connections?user=${who.id}`, {add: {type: "jellyfin", name: "Home", url, token: "tok-secret", userId: "u1", account: "me"}})
  const servers = async cookies => (await call("/internal/session", null, cookies)).data.connections
  const mine = (await add(boss, "http://192.168.1.5:8096")).data.connections[0]
  assert.ok(!JSON.stringify(mine).includes("tok-secret"))
  assert.deepEqual((await servers(owner)).map(c => [c.token, c.trusted]), [["tok-secret", true]])
  assert.deepEqual(await servers(ann.cookies), [])
  await call(`/internal/connections?user=${boss.id}`, {add: {type: "jellyfin", name: "Home", url: "http://192.168.1.5:8096", token: "tok-secret", userId: "u1", account: "me", home: ["http://10.0.0.2:1"]}})
  assert.deepEqual((await servers(owner))[0].home, ["http://10.0.0.2:1"])
  const share = (who, people) => call(`/internal/connections?user=${who.id}`, {share: mine.id, with: people})
  await share(boss, [her.id]); assert.deepEqual((await servers(ann.cookies)).map(c => c.home), [[]], "she isn't told where it is")
  await share(boss, []); assert.equal((await servers(ann.cookies)).length, 0)
  await share(boss, ["*"]); assert.equal((await servers(ann.cookies)).length, 1)
  const seen = (await call(`/internal/connections?user=${her.id}`)).data.connections[0]
  assert.deepEqual([seen.mine, seen.url, seen.shared], [false, "", []], "she can use it but not see its address")
  await call(`/internal/connections?user=${her.id}`, {remove: mine.id}); assert.equal((await servers(owner)).length, 1, "she can't remove it")
  await add(her, "http://10.0.0.9"); await add(her, "http://192.168.1.5:8096")
  assert.deepEqual((await servers(ann.cookies)).map(c => c.trusted), [false, true, true])
  assert.deepEqual((await servers(ann.cookies)).map(c => c.own), [true, true, false], "only her own sign-ins may reach her browser")
  const hers = (await call(`/internal/connections?user=${her.id}`)).data.connections[0]
  assert.match((await call(`/internal/connections?user=${her.id}`, {share: hers.id, with: ["*"]})).data.error, /owner/)
  for (const f of ["mizly.db", "mizly.db-wal"]) assert.ok(!readFileSync(join(process.env.DATA_DIR, f)).includes("tok-secret"))
  assert.equal((await call(`/internal/people?user=${bossId}`)).data.people.find(p => p.id === boss.id)?.kinds ?? null, mine.type, "the admin page counts who uses what")
  await call(`/internal/people?user=${bossId}`, {remove: her.id})
  assert.equal((await servers(owner)).length, 1)
})
test("closing sign-up doesn't let in who came while it was open", async () => {
  const boss = bossId, set = open => call(`/internal/settings?user=${boss}`, {open}), all = async c => { const u = (await call("/internal/session", null, c)).data; return [u.connections.length, u.ownerUrls.length] }
  const {id} = (await call(`/internal/connections?user=${boss}`)).data.connections[0]
  await call(`/internal/connections?user=${boss}`, {share: id, with: ["*"]})
  const {link} = (await call(`/internal/people?user=${boss}`, {invite: "Friend"})).data
  await set(true)
  const stranger = (await call("/api/auth/sign-up/email", account("stranger"))).cookies, friend = (await call("/api/auth/sign-up/email", account("friend"), await accept(link))).cookies
  assert.deepEqual([await all(stranger), await all(friend)], [[0, 0], [0, 0]])
  await set(false)
  assert.deepEqual([await all(stranger), await all(friend)], [[0, 0], [1, 1]])
  const {id: her} = (await call("/internal/session", null, stranger)).data
  await call(`/internal/connections?user=${boss}`, {share: id, with: [her]})
  assert.deepEqual(await all(stranger), [1, 0], "sharing it with them by name works")
  await call(`/internal/people?user=${boss}`, {remove: her})
  await call(`/internal/connections?user=${boss}`, {share: id, with: []})
})
test("one person can't add servers without end", async () => {
  const add = n => call("/internal/connections?user=greedy", {add: {type: "jellyfin", name: "x", url: `http://s${n}.example`, token: "t", userId: "u", account: "a"}})
  for (let n = 0; n < 50; n++) assert.ok((await add(n)).data.connections)
  assert.match((await add(50)).data.error, /50/)
  assert.ok((await add(0)).data.connections, "signing in again to one of them still works")
})
test("everyone keeps their own preferences", async () => {
  await call("/internal/prefs?user=a", {theme: "black"})
  assert.deepEqual((await call("/internal/prefs?user=a")).data, {theme: "black"})
  assert.deepEqual((await call("/internal/prefs?user=b")).data, {})
  const many = {order: Array.from({length: 2000}, (_, n) => `søster/${n}`.padEnd(40, "é"))}   // somebody with very many libraries
  await call("/internal/prefs?user=b", many)
  assert.deepEqual((await call("/internal/prefs?user=b")).data, many)
})
test("Google keys and email are set from the page", async () => {
  assert.match((await call(`/internal/settings?user=${bossId}`, {google: {id: "g"}})).data.error, /secret/)
  const saved = (await call(`/internal/settings?user=${bossId}`, {google: {id: "g", secret: "hidden"}})).data
  assert.deepEqual(saved.google, {id: "g"})
  assert.equal((await call("/api/auth/options")).data.google, true)
  // Trackers
  assert.deepEqual((await call(`/internal/settings?user=${bossId}`, {services: {trakt: {id: "t"}, simkl: {id: "s"}, other: {id: "x"}}})).data.services, {trakt: "t", simkl: "s"})
  assert.deepEqual((await call(`/internal/settings?user=${bossId}`, {services: {simkl: {id: ""}}})).data.services, {trakt: "t"})
  assert.deepEqual((await call("/internal/services")).data, {trakt: {id: "t"}})
  assert.match((await call(`/internal/settings?user=${bossId}`, {mail: {host: "127.0.0.1", port: 9, from: "a@b.c"}})).data.error, /mail server/)
  assert.equal((await call(`/internal/settings?user=${bossId}`)).data.mail, null)
  assert.equal((await call("/internal/session", null, owner)).data.role, "owner", "changing settings keeps people signed in")
})
test("the owner can make a reset link for someone", async () => {
  const boss = (await call("/internal/session", null, owner)).data
  assert.match((await call(`/internal/people?user=${bossId}`, {reset: boss.id})).data.reset, /^https:\/\/watch\.example\/#\/reset\/\S+$/)
})
test("password reset works once and signs out other devices", async () => {
  await call("/api/auth/request-password-reset", {email: "jake@example.com"})
  const token = said.join("\n").match(/#\/reset\/(\S+)/)[1]
  assert.equal((await call("/api/auth/reset-password", {token, newPassword: "a newer password"})).status, 200)
  assert.equal((await call("/internal/session", null, owner)).data, null)
  assert.notEqual((await call("/api/auth/reset-password", {token, newPassword: "a third password"})).status, 200)
  assert.equal((await call("/api/auth/sign-in/username", {username: "jake", password: "a newer password"})).status, 200)
})
test("Google hands over to the right place", async () => {
  const to = new URL((await call("/api/auth/sign-in/social", {provider: "google", callbackURL: "/", errorCallbackURL: "/"})).data.url)
  assert.equal(to.host, "accounts.google.com")
  assert.equal(to.searchParams.get("redirect_uri"), "https://watch.example/api/auth/callback/google")
})
test("a first Google sign-in needs an invite too", async () => {
  const real = globalThis.fetch
  const {privateKey, publicKey} = generateKeyPairSync("rsa", {modulusLength: 2048})
  const {SignJWT, exportJWK} = await import("jose")
  let nonce
  globalThis.fetch = async (to, init) => {
    const url = String(to?.url ?? to)
    if (url.startsWith(base)) return real(to, init)
    if (url.includes("certs")) return Response.json({keys: [{...await exportJWK(publicKey), kid: "k", alg: "RS256", use: "sig"}]})
    const id_token = await new SignJWT({email: "gina@example.com", email_verified: true, name: "Gina", picture: "", ...(nonce && {nonce})})
      .setProtectedHeader({alg: "RS256", kid: "k"}).setIssuer("https://accounts.google.com").setAudience("g").setSubject("42").setIssuedAt().setExpirationTime("1h").sign(privateKey)
    return Response.json({access_token: "a", token_type: "Bearer", expires_in: 3600, id_token})
  }
  try {
    const google = async extra => {
      const start = await call("/api/auth/sign-in/social", {provider: "google", callbackURL: "/", errorCallbackURL: "/"})
      const asked = new URL(start.data.url).searchParams
      nonce = asked.get("nonce")
      const r = await real(`${base}/api/auth/callback/google?code=c&state=${asked.get("state")}`, {redirect: "manual", headers: {"X-Client-Ip": "10.1.1.1", Cookie: [start.cookies, extra].filter(Boolean).join("; ")}})
      return {to: r.headers.get("location"), cookies: r.headers.getSetCookie().map(c => c.split(";")[0]).join("; ")}
    }
    const refused = await google()
    assert.match(refused.to, /error=/)
    assert.equal((await call("/internal/session", null, refused.cookies)).data, null)
    const welcome = await google(await accept((await call(`/internal/people?user=${bossId}`, {invite: "Gina"})).data.link))
    assert.equal((await call("/internal/session", null, welcome.cookies)).data?.role, "member", welcome.to)
    assert.equal((await call("/internal/session", null, (await google()).cookies)).data?.role, "member", "no invite needed the second time")
  } finally { globalThis.fetch = real }
})
test("anyone can join while sign-ups are open, without reaching the owner's servers", async () => {
  const mine = (await call(`/internal/connections?user=${(await call(`/internal/people?user=${bossId}`)).data.people.find(p => p.role === "owner").id}`)).data.connections[0]
  const boss = (await call(`/internal/people?user=${bossId}`)).data.people.find(p => p.role === "owner")
  await call(`/internal/connections?user=${boss.id}`, {share: mine.id, with: ["*"]})
  assert.equal((await call("/api/auth/sign-up/email", account("eve"))).status, 403)
  assert.equal((await call(`/internal/settings?user=${bossId}`, {open: true})).data.open, true)
  assert.equal((await call("/api/auth/options")).data.open, true)
  const eve = await call("/api/auth/sign-up/email", account("eve", {role: "owner"}))
  const she = (await call("/internal/session", null, (eve.status === 200 ? eve : await call("/api/auth/sign-up/email", account("eve"))).cookies)).data
  assert.deepEqual([she.role, she.connections, she.ownerUrls], ["member", [], []], "not even one that was shared with everyone who was invited")
  await call(`/internal/connections?user=${boss.id}`, {share: mine.id, with: ["*"]})
  assert.deepEqual((await call(`/internal/connections?user=${boss.id}`)).data.connections[0].shared, [])
  await call(`/internal/connections?user=${boss.id}`, {share: mine.id, with: [she.id]})
  assert.deepEqual((await call(`/internal/connections?user=${boss.id}`)).data.connections[0].shared, [she.id])
})
test("admins look after members, and can't reach the owner or each other", async () => {
  const as = async (cookies, path, body) => { const {id} = (await call("/internal/session", null, cookies)).data; return (await call(`/internal/${path}?user=${id}`, body)).data }
  const [ada, bo, cy] = await Promise.all(["ada", "bo1", "cy1"].map(n => call("/api/auth/sign-up/email", account(n)))), id = async who => (await call("/internal/session", null, who.cookies)).data.id
  const [adaId, boId, cyId] = await Promise.all([id(ada), id(bo), id(cy)]), boss = cookies => call(`/internal/people?user=${bossId}`, cookies)
  assert.match((await as(ada.cookies, "people", {id: boId, admin: true})).error, /can't/)
  await boss({id: adaId, admin: true}); await boss({id: boId, admin: true})
  assert.equal((await call("/internal/session", null, ada.cookies)).data.role, "admin")
  for (const d of [{remove: bossId}, {reset: bossId}, {remove: boId}, {reset: boId}, {id: bossId, admin: false}]) assert.match((await as(ada.cookies, "people", d)).error, /can't/, JSON.stringify(d))
  assert.match((await as(ada.cookies, "people", {id: cyId, admin: true})).error, /owner/)
  assert.match((await as(ada.cookies, "people", {reset: cyId})).reset, /reset/)
  assert.deepEqual(await as(ada.cookies, "settings"), {open: true}, "mail and Google keys stay with the owner")
  assert.match((await as(ada.cookies, "settings", {mail: null, open: true})).error, /owner/)
  assert.equal((await as(ada.cookies, "settings", {open: false})).open, false)
  const left = (await as(ada.cookies, "people", {remove: cyId})).people
  assert.ok(!left.some(p => p.id === cyId)); assert.deepEqual(left.slice(0, 3).map(p => p.role), ["owner", "admin", "admin"])
  assert.equal((await call("/internal/session", null, cy.cookies)).data, null)
  assert.ok((await boss({id: bossId, admin: false})).data.error)
  assert.equal((await boss({id: adaId, admin: false})).data.people.find(p => p.id === adaId).role, "member")
  assert.equal((await boss({remove: boId})).data.people.some(p => p.id === boId), false)
})
test("secrets are kept private", () => assert.match(readFileSync(join(process.env.DATA_DIR, "secret"), "utf8"), /^[0-9a-f]{64}$/))

test("a copy a day, the last seven, and one of them brings everything back", async () => {
  const from = join(process.env.DATA_DIR, "backup")
  for (const day of ["01", "02", "03", "04", "05", "06", "07", "08", "09"]) keepCopy("2027-01-" + day)
  assert.deepEqual(readdirSync(from).sort(), [...["03", "04", "05", "06", "07", "08", "09"].map(d => `mizly-2027-01-${d}.db`), "secret"])
  assert.equal(statSync(from).mode & 0o77, 0)
  // A new server with only that folder: the owner signs in there as before
  const folder = mkdtempSync(join(tmpdir(), "wc-")), start = () => spawnSync(process.execPath, ["-e", `const {server} = await import("./server.mjs"); server.on("listening", async () => {
    const r = await fetch("http://127.0.0.1:" + server.address().port + "/api/auth/sign-in/email", {method: "POST", headers: {"Content-Type": "application/json", Origin: "https://watch.example", "X-Site-Host": "watch.example", "X-Client-Ip": "1.2.3.4"}, body: JSON.stringify({email: "jake@example.com", password: "a newer password"})})
    console.log("signed in " + r.status); process.exit(0) })`], {cwd: import.meta.dirname, encoding: "utf8", env: {...process.env, DATA_DIR: folder}})
  copyFileSync(join(from, "mizly-2027-01-09.db"), join(folder, "mizly.db"))
  const without = start()
  assert.match(without.stderr, /secret is missing/)
  assert.ok(!readdirSync(folder).includes("secret"), "no new key is made next to old accounts")
  writeFileSync(join(folder, "secret"), "")
  assert.match(start().stderr, /secret is damaged/)
  copyFileSync(join(from, "secret"), join(folder, "secret"))
  const back = start()
  assert.match(back.stdout, /signed in 200/, back.stderr)
})
