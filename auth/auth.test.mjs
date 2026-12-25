import assert from "node:assert/strict"
import {generateKeyPairSync, verify} from "node:crypto"
import {once} from "node:events"
import {mkdtempSync, readFileSync} from "node:fs"
import {tmpdir} from "node:os"
import {join} from "node:path"
import {after, test} from "node:test"

const said = [], log = console.log
console.log = (...a) => said.push(a.join(" "))
const keys = generateKeyPairSync("ec", {namedCurve: "P-256"})
Object.assign(process.env, {AUTH_PORT: "0", PUBLIC_URL: "https://watch.example", DATA_DIR: mkdtempSync(join(tmpdir(), "wc-")), GOOGLE_CLIENT_ID: "g", GOOGLE_CLIENT_SECRET: "s",
  APPLE_CLIENT_ID: "app", APPLE_TEAM_ID: "team", APPLE_KEY_ID: "kid", APPLE_PRIVATE_KEY: keys.privateKey.export({type: "pkcs8", format: "pem"}).replaceAll("\n", "\\n")})
const {server, auth} = await import("./server.mjs")
if (!server.listening) await once(server, "listening")
const base = `http://127.0.0.1:${server.address().port}`
after(() => { server.close(); console.log = log })

let ip = 0
async function call(path, body, cookies = "") {
  const r = await fetch(base + path, {method: body ? "POST" : "GET", redirect: "manual", body: body && JSON.stringify(body),
    headers: {Origin: "https://watch.example", Cookie: cookies, "X-Client-Ip": `10.0.0.${++ip}`, ...(body && {"Content-Type": "application/json"})}})
  return {status: r.status, data: await r.json().catch(() => null), cookies: r.headers.getSetCookie().map(c => c.split(";")[0]).join("; "), set: r.headers.getSetCookie()}
}
const account = (name, extra) => ({name, username: name, email: `${name}@example.com`, password: "a long password", ...extra})
const accept = async link => (await call("/api/auth/invite", {token: link.split("/").pop()})).cookies
const ownerLink = said.join("\n").match(/https:\S+#\/invite\/\S+/)[0]
let owner

test("nobody can join without an invite", async () => {
  assert.equal((await call("/api/auth/sign-up/email", account("eve"))).status, 403)
  assert.equal((await call("/api/auth/sign-up/email", account("eve"), "invite=guess")).status, 403)
  assert.equal((await call("/api/auth/invite", {token: "guess"})).status, 404)
})
test("the first link makes the owner, once", async () => {
  const cookies = await accept(ownerLink)
  const joined = await call("/api/auth/sign-up/email", account("jake"), cookies)
  assert.equal(joined.status, 200, JSON.stringify(joined.data))
  assert.ok(joined.set.every(c => /HttpOnly/i.test(c) && /Secure/i.test(c) && /SameSite=Lax/i.test(c)))
  owner = joined.cookies
  assert.equal((await call("/internal/session", null, owner)).data.role, "owner")
  assert.equal((await call("/api/auth/sign-up/email", account("eve"), cookies)).status, 403)
})
test("username and email both sign in; a wrong password doesn't", async () => {
  assert.equal((await call("/api/auth/sign-in/username", {username: "Jake", password: "a long password"})).status, 200)
  assert.equal((await call("/api/auth/sign-in/email", {email: "jake@example.com", password: "a long password"})).status, 200)
  assert.equal((await call("/api/auth/sign-in/username", {username: "jake", password: "wrong password"})).status, 401)
})
test("members can't make themselves owner, and removal signs them out", async () => {
  const {link} = (await call("/internal/people", {invite: "Ann"})).data
  const cookies = await accept(link)
  assert.notEqual((await call("/api/auth/sign-up/email", account("ann", {role: "owner"}), cookies)).data?.user?.role, "owner")
  let ann = await call("/api/auth/sign-up/email", account("ann"), cookies)
  if (ann.status !== 200) ann = await call("/api/auth/sign-in/username", {username: "ann", password: "a long password"})
  await call("/api/auth/update-user", {role: "owner"}, ann.cookies)
  const me = (await call("/internal/session", null, ann.cookies)).data
  assert.equal(me.role, "member")
  const left = (await call("/internal/people", {remove: me.id})).data
  assert.deepEqual(left.people.map(p => p.name), ["jake"])
  assert.equal((await call("/internal/session", null, ann.cookies)).data, null)
  const boss = (await call("/internal/session", null, owner)).data
  assert.equal((await call("/internal/people", {remove: boss.id})).data.people.length, 1, "the owner can't be removed")
})
test("a cancelled invite stops working", async () => {
  const {link, invites} = (await call("/internal/people", {invite: "Bob"})).data
  await call("/internal/people", {cancel: invites.at(-1).id})
  assert.equal((await call("/api/auth/invite", {token: link.split("/").pop()})).status, 404)
})
test("password reset works once and signs out other devices", async () => {
  await call("/api/auth/request-password-reset", {email: "jake@example.com"})
  const token = said.join("\n").match(/#\/reset\/(\S+)/)[1]
  assert.equal((await call("/api/auth/reset-password", {token, newPassword: "a newer password"})).status, 200)
  assert.equal((await call("/internal/session", null, owner)).data, null)
  assert.notEqual((await call("/api/auth/reset-password", {token, newPassword: "a third password"})).status, 200)
  assert.equal((await call("/api/auth/sign-in/username", {username: "jake", password: "a newer password"})).status, 200)
})
test("Google and Apple hand over to the right place", async () => {
  for (const [provider, host] of [["google", "accounts.google.com"], ["apple", "appleid.apple.com"]]) {
    const to = new URL((await call("/api/auth/sign-in/social", {provider, callbackURL: "/", errorCallbackURL: "/"})).data.url)
    assert.equal(to.host, host)
    assert.equal(to.searchParams.get("redirect_uri"), `https://watch.example/api/auth/callback/${provider}`)
  }
  const [head, claims, signature] = auth.options.socialProviders.apple.clientSecret.split(".")
  assert.ok(verify("sha256", Buffer.from(`${head}.${claims}`), {key: keys.publicKey, dsaEncoding: "ieee-p1363"}, Buffer.from(signature, "base64url")))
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
    const welcome = await google(await accept((await call("/internal/people", {invite: "Gina"})).data.link))
    assert.equal((await call("/internal/session", null, welcome.cookies)).data?.name, "Gina", welcome.to)
    assert.equal((await call("/internal/session", null, (await google()).cookies)).data?.name, "Gina", "no invite needed the second time")
  } finally { globalThis.fetch = real }
})
test("secrets are kept private", () => assert.match(readFileSync(join(process.env.DATA_DIR, "secret"), "utf8"), /^[0-9a-f]{64}$/))
