// Mizly's accounts, saved servers and settings. Better Auth handles signing in.
// The Go server starts this and is the only thing that can reach it.
import {createCipheriv, createDecipheriv, createHash, hkdfSync, randomBytes, timingSafeEqual} from "node:crypto"
import {copyFileSync, existsSync, mkdirSync, readFileSync, readdirSync, renameSync, rmSync, writeFileSync} from "node:fs"
import {createServer} from "node:http"
import {join} from "node:path"
import {DatabaseSync} from "node:sqlite"
import {betterAuth} from "better-auth"
import {APIError} from "better-auth/api"
import {getMigrations} from "better-auth/db/migration"
import {fromNodeHeaders, toNodeHandler} from "better-auth/node"
import {username} from "better-auth/plugins"
import nodemailer from "nodemailer"

const env = process.env
const data = env.DATA_DIR || "data"
mkdirSync(data, {recursive: true, mode: 0o700})
const secretFile = join(data, "secret"), dbFile = join(data, "mizly.db")
// A new key next to old accounts would lock everyone's servers away for good, so that has to be put right by a person.
if (!existsSync(secretFile)) {
  if (existsSync(dbFile)) throw new Error(`${secretFile} is missing. Put it back from the folder "backup" or your own copy. See Backup in docs/server.md`)
  writeFileSync(secretFile, randomBytes(32).toString("hex"), {mode: 0o600})
}
const secret = readFileSync(secretFile, "utf8")
if (secret.trim().length < 64) throw new Error(`${secretFile} is damaged. Put it back from the folder "backup" or your own copy. See Backup in docs/server.md`)

// ---------- storage
const hadAccounts = existsSync(dbFile), db = new DatabaseSync(dbFile)
/** One copy a day of everything that can't be made again, the last seven. At the start it comes first, before a new version changes anything. */
export function keepCopy(day = new Date().toISOString().slice(0, 10)) {
  const folder = join(data, "backup"), file = join(folder, `mizly-${day}.db`)
  if (existsSync(file)) return
  try {
    mkdirSync(folder, {recursive: true, mode: 0o700})
    rmSync(file + ".new", {force: true})
    db.prepare("VACUUM INTO ?").run(file + ".new")
    copyFileSync(secretFile, join(folder, "secret"))
    renameSync(file + ".new", file)   // only a whole one gets the name
    for (const old of readdirSync(folder).filter(n => /^mizly-[\d-]+\.db$/.test(n)).sort().slice(0, -7)) rmSync(join(folder, old))
  } catch (e) { console.error("Today's backup couldn't be made, so the older ones stay:", e.message) }
}
if (hadAccounts) keepCopy()
setInterval(() => keepCopy(), 36e5).unref()
db.exec(`PRAGMA journal_mode = WAL; PRAGMA foreign_keys = ON;
CREATE TABLE IF NOT EXISTS invite (id TEXT PRIMARY KEY, note TEXT NOT NULL, role TEXT NOT NULL, expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS setting (name TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS connection (id TEXT PRIMARY KEY, person TEXT NOT NULL, type TEXT NOT NULL, name TEXT NOT NULL, url TEXT NOT NULL,
  token TEXT NOT NULL, user_id TEXT NOT NULL, account TEXT NOT NULL, UNIQUE (person, type, url));
CREATE TABLE IF NOT EXISTS pref (person TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS share (connection TEXT NOT NULL REFERENCES connection ON DELETE CASCADE, person TEXT NOT NULL, PRIMARY KEY (connection, person))`)
// Since December 2026: where the server is inside its own home, as a list.
if (!db.prepare("SELECT 1 FROM pragma_table_info('connection') WHERE name = 'home'").get()) db.exec("ALTER TABLE connection ADD COLUMN home TEXT NOT NULL DEFAULT '[]'")
const all = (sql, ...a) => db.prepare(sql).all(...a), one = (sql, ...a) => db.prepare(sql).get(...a), run = (sql, ...a) => db.prepare(sql).run(...a)

// Server tokens, the Google secret and the mail password are locked with the key in the secret file.
const lock = Buffer.from(hkdfSync("sha256", secret, "", "mizly storage", 32))
function seal(text) {
  const iv = randomBytes(12), c = createCipheriv("aes-256-gcm", lock, iv)
  return Buffer.concat([iv, c.update(text, "utf8"), c.final(), c.getAuthTag()]).toString("base64")
}
function unseal(text) {
  const b = Buffer.from(text, "base64"), d = createDecipheriv("aes-256-gcm", lock, b.subarray(0, 12))
  d.setAuthTag(b.subarray(-16))
  return Buffer.concat([d.update(b.subarray(12, -16)), d.final()]).toString("utf8")
}
const setting = name => { const r = one("SELECT value FROM setting WHERE name = ?", name); return r ? JSON.parse(unseal(r.value)) : null }
const set = (name, value) => value == null ? run("DELETE FROM setting WHERE name = ?", name)
  : run("INSERT INTO setting VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value", name, seal(JSON.stringify(value)))

// PUBLIC_URL is only a way back in if the saved address stops working.
const address = () => env.PUBLIC_URL ? new URL(env.PUBLIC_URL).origin : setting("address") ?? "http://localhost:8000"
class Refused extends Error {}

// Anyone can make an account, unless the owner turned that off.
const open = () => !setting("private")

// ---------- invites
// Only a fingerprint of an invite is stored, so a copy of the database can't be used to join.
const fingerprint = token => createHash("sha256").update(token).digest("hex")
function invite(note, role, hours) {
  const token = randomBytes(18).toString("base64url")
  run("INSERT INTO invite VALUES (?, ?, ?, ?)", fingerprint(token), note, role, Date.now() + hours * 3600e3)
  return token
}
const cookie = (headers, name) => (headers?.get("cookie") ?? "").split("; ").find(c => c.startsWith(name + "="))?.slice(name.length + 1) ?? ""
const inviteCookie = token => ({"Set-Cookie": `invite=${token}; Path=/api/auth; Max-Age=3600; HttpOnly; SameSite=Lax${address().startsWith("https:") ? "; Secure" : ""}`})

// A new Mizly belongs to whoever opens it first, so that only works for an hour after starting.
const setupEnds = Date.now() + 3600e3
const isNew = () => !one("SELECT 1 FROM user")

// ---------- email
const transport = m => nodemailer.createTransport({host: m.host, port: m.port, secure: m.port === 465, requireTLS: m.port !== 465,
  ...(m.username && {auth: {user: m.username, pass: m.password}}), connectionTimeout: 10000})
const wanted = new Map()   // reset links the owner asked for, by email address
async function sendReset({user, token}) {
  const link = `${address()}/#/reset/${token}`, give = wanted.get(user.email), m = setting("mail")
  if (give) return give(link)
  if (m) await transport(m).sendMail({from: m.from, to: user.email, subject: "Reset your Mizly password",
    text: `Choose a new password here: ${link}\nIf you didn't ask for this, ignore it.`})
  else console.log(`Email isn't set up, so pass this on yourself.\nPassword reset for ${user.email}: ${link}`)
}

// ---------- Better Auth, rebuilt whenever a setting changes
export let auth
let better
async function build() {
  const google = setting("google"), base = address()
  auth = betterAuth({
    appName: "Mizly",
    baseURL: base,
    secret,
    database: db,
    // The address the page itself was opened at is always fine: a request from another site names a different one.
    trustedOrigins: request => { const host = request?.headers.get("x-site-host"); return host ? [`http://${host}`, `https://${host}`] : [] },
    socialProviders: google ? {google: {clientId: google.id, clientSecret: google.secret, prompt: "select_account"}} : {},
    emailAndPassword: {enabled: true, minPasswordLength: 10, revokeSessionsOnPasswordReset: true, sendResetPassword: sendReset},
    plugins: [username()],
    disabledPaths: ["/is-username-available"],
    user: {additionalFields: {role: {type: "string", input: false, defaultValue: "member"}, invited: {type: "boolean", required: false, input: false, returned: false}}},
    onAPIError: {errorURL: base + "/"},
    rateLimit: {enabled: true},
    advanced: {ipAddress: {ipAddressHeaders: ["x-client-ip"]}},
    databaseHooks: {user: {create: {before: async (user, ctx) => {
      // Every way of joining ends here: password and Google. Using an invite deletes it, so it works once.
      const found = one("DELETE FROM invite WHERE id = ? AND expires > ? RETURNING role", fingerprint(cookie(ctx?.headers ?? ctx?.request?.headers, "invite")), Date.now())
      if (found ? found.role === "owner" && !isNew() : isNew() || !open()) throw new APIError("FORBIDDEN", {code: "INVITE_NEEDED", message: "You need an invite link to join"})
      return {data: {...user, role: found?.role ?? "member", invited: !!found}}
    }}}},
  })
  better = toNodeHandler(auth)
}
await build()
await (await getMigrations(auth.options)).runMigrations()
// Accounts from before December 2026 don't say how they came. While anyone may join, none of them counts as invited.
run("UPDATE user SET invited = ? WHERE invited IS NULL", open() ? 0 : 1)
run("DELETE FROM invite WHERE expires <= ? OR role = 'owner'", Date.now())

// ---------- what Go asks for
// A person's servers: their own, and those the owner shared with them or, while only invited people can join, with everyone.
// Somebody who made an account while anyone could stays a stranger after that, so they only get what is shared with them by name.
const known = person => !open() && !!one("SELECT 1 FROM user WHERE id = ? AND (invited = 1 OR role = 'owner')", person)
const usable = person => all(`SELECT c.*, u.role AS by_role FROM connection c JOIN user u ON u.id = c.person
  WHERE c.person = ?1 OR EXISTS (SELECT 1 FROM share s WHERE s.connection = c.id AND s.person IN (?1, ?2)) ORDER BY c.person <> ?1, c.rowid`, person, known(person) ? "*" : person)
const ownerURLs = () => all("SELECT DISTINCT c.url FROM connection c JOIN user u ON u.id = c.person WHERE u.role = 'owner'").map(r => r.url)

const MOST = 50   // servers of one person, because every page asks all of them

const connections = person => ({
  connections: usable(person).map(c => ({id: c.id, type: c.type, name: c.name, account: c.account, url: c.person === person ? c.url : "", mine: c.person === person, open: open(),
    shared: c.person === person ? all("SELECT person FROM share WHERE connection = ?", c.id).map(s => s.person).filter(p => p !== "*" || !open()) : []})),
})
const role = person => one("SELECT role FROM user WHERE id = ?", person)?.role
// An admin looks after members. Only the owner can touch admins, and nobody can touch the owner.
const mayChange = (person, other) => ({owner: ["admin", "member"], admin: ["member"]})[role(person)]?.includes(role(other)) ?? false
const people = () => ({
  people: all(`SELECT id, name, email, role, createdAt AS joined, (SELECT MAX(updatedAt) FROM session WHERE userId = user.id) AS seen,
    (SELECT COUNT(*) FROM connection WHERE person = user.id AND type NOT IN ('seerr', 'plexaccount', 'sonarr', 'radarr', 'metadb', 'trakt', 'simkl', 'mdblist', 'anilist')) AS servers,
    (SELECT GROUP_CONCAT(DISTINCT type) FROM connection WHERE person = user.id AND type NOT IN ('seerr', 'plexaccount', 'sonarr', 'radarr', 'metadb', 'trakt', 'simkl', 'mdblist', 'anilist')) AS kinds FROM user ORDER BY role <> 'owner', role <> 'admin', createdAt`),
  invites: all("SELECT id, note FROM invite WHERE expires > ? AND role = 'member' ORDER BY expires", Date.now()),
})
const settings = person => {
  if (role(person) !== "owner") return {open: open()}   // the rest can reach everyone's accounts, so it stays with the owner
  const google = setting("google"), m = setting("mail")
  return {open: open(), address: address(), fixed: !!env.PUBLIC_URL, services: Object.fromEntries(Object.entries(setting("services") ?? {}).map(([k, v]) => [k, v.id])), google: google && {id: google.id}, mail: m && {host: m.host, port: m.port, username: m.username, from: m.from}}
}
const SERVICES = ["trakt", "simkl", "mdblist", "anilist", "discord"]   // where Mizly is known as an app
const text = (v, max = 500) => typeof v === "string" ? v.trim().slice(0, max) : ""

const internal = {
  "GET session": async req => {
    const found = await auth.api.getSession({headers: fromNodeHeaders(req.headers)})
    if (!found) return null
    const trusted = found.user.role === "owner" || known(found.user.id) ? ownerURLs() : []   // strangers stay out of the owner's home network
    return {id: found.user.id, role: found.user.role, ownerUrls: trusted, connections: usable(found.user.id).map(c => ({
      id: c.id, type: c.type, name: c.name, url: c.url, token: unseal(c.token), userId: c.user_id, trusted: c.by_role === "owner" || trusted.includes(c.url),
      own: c.person === found.user.id, home: c.person === found.user.id ? JSON.parse(c.home) : []}))}
  },

  "GET connections": (_, person) => connections(person),
  "POST connections": (_, person, d) => {
    if (d.add) {
      const a = d.add
      if (one("SELECT COUNT(*) AS n FROM connection WHERE person = ? AND NOT (type = ? AND url = ?)", person, a.type, a.url).n >= MOST) throw new Refused(`That's as many servers as fit: ${MOST}`)
      run(`INSERT INTO connection (id, person, type, name, url, token, user_id, account, home) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (person, type, url) DO UPDATE SET name = excluded.name, token = excluded.token, user_id = excluded.user_id, account = excluded.account, home = excluded.home`,
        randomBytes(9).toString("base64url"), person, a.type, a.name, a.url, seal(a.token), a.userId, a.account, JSON.stringify(a.home ?? []))
    }
    if (d.remove) run("DELETE FROM connection WHERE id = ? AND person = ?", text(d.remove), person)
    if (d.share && Array.isArray(d.with)) {
      const mine = one("SELECT c.id FROM connection c JOIN user u ON u.id = c.person WHERE c.id = ? AND c.person = ? AND u.role = 'owner'", text(d.share), person)
      if (!mine) throw new Refused("Only the owner can share a server")
      run("DELETE FROM share WHERE connection = ?", mine.id)
      for (const p of d.with) if (p === "*" && !open() || one("SELECT 1 FROM user WHERE id = ?", text(p))) run("INSERT OR IGNORE INTO share VALUES (?, ?)", mine.id, p)
    }
    return connections(person)
  },

  // How each person likes things. Only the page reads these, so they are kept as they come.
  "GET prefs": (_, person) => JSON.parse(one("SELECT value FROM pref WHERE person = ?", person)?.value ?? "{}"),
  "POST prefs": (_, person, d) => { run("INSERT INTO pref VALUES (?, ?) ON CONFLICT (person) DO UPDATE SET value = excluded.value", person, JSON.stringify(d)); return d },

  // Go has already checked that the owner is asking for these.
  "GET people": people,
  "POST people": async (_, person, d) => {
    const other = text(d.remove ?? d.reset ?? d.id)
    if (other && !mayChange(person, other) && !(d.reset && role(person) === "owner")) throw new Refused("You can't change that account")
    if (typeof d.admin === "boolean") {
      if (role(person) !== "owner") throw new Refused("Only the owner can choose admins")
      run("UPDATE user SET role = ? WHERE id = ? AND role <> 'owner'", d.admin ? "admin" : "member", other)
    }
    let extra = {}
    if (typeof d.invite === "string") extra = {link: `${address()}/#/invite/${invite(text(d.invite, 60) || "Guest", "member", 168)}`}
    if (d.cancel) run("DELETE FROM invite WHERE id = ? AND role = 'member'", text(d.cancel))
    if (d.reset) {
      const user = one("SELECT name, email FROM user WHERE id = ?", text(d.reset))
      if (user) {
        const link = new Promise((give, no) => { wanted.set(user.email, give); setTimeout(no, 5000, new Refused("Couldn't make a reset link")).unref() })
        try { await auth.api.requestPasswordReset({body: {email: user.email}}); extra = {reset: await link, name: user.name} } finally { wanted.delete(user.email) }
      }
    }
    if (d.remove && one("SELECT 1 FROM user WHERE id = ? AND role <> 'owner'", text(d.remove))) {
      const {internalAdapter} = await auth.$context
      await internalAdapter.deleteUserSessions(d.remove)
      await internalAdapter.deleteUser(d.remove)
      run("DELETE FROM connection WHERE person = ?", d.remove)
      run("DELETE FROM share WHERE person = ?", d.remove)
      run("DELETE FROM pref WHERE person = ?", d.remove)
    }
    return {...extra, ...people()}
  },

  "GET services": () => setting("services") ?? {},

  "GET settings": (_, person) => settings(person),
  "POST settings": async (_, person, d) => {
    if (role(person) !== "owner" && Object.keys(d).some(k => k !== "open")) throw new Refused("Only the owner can change that")
    if ("open" in d) set("private", d.open ? null : true)
    if ("google" in d) {
      const id = text(d.google?.id), saved = setting("google")
      const key = text(d.google?.secret) || (saved?.id === id ? saved.secret : "")
      if (d.google && (!id || !key)) throw new Refused("Google sign-in needs both the client ID and the client secret")
      set("google", d.google && {id, secret: key})
    }
    if (d.services && typeof d.services === "object") {
      const now = setting("services") ?? {}
      for (const name of SERVICES) if (name in d.services) {
        const id = text(d.services[name]?.id, 200)
        if (id) now[name] = {id}; else delete now[name]
      }
      set("services", now)
    }
    if ("mail" in d) {
      let m = null
      if (d.mail) {
        const saved = setting("mail")
        m = {host: text(d.mail.host), port: Number(d.mail.port), username: text(d.mail.username), from: text(d.mail.from), password: typeof d.mail.password === "string" ? d.mail.password : ""}
        if (!m.password && saved && saved.host === m.host && saved.username === m.username) m.password = saved.password
        if (!m.host || !m.from || !Number.isInteger(m.port) || m.port < 1 || m.port > 65535) throw new Refused("Email needs a server, a port and a from address")
        try { await transport(m).verify() } catch (e) { throw new Refused(e.code === "EAUTH" ? "The mail server didn't accept that username and password" : "Couldn't connect to that mail server securely. Check the server and port") }
      }
      set("mail", m)
    }
    if (d.address) {
      // Go only passes on the address the owner is using right now, so this can't lock anyone out.
      set("address", new URL(text(d.address)).origin)
    }
    await build()
    return settings(person)
  },
}

// ---------- listening
const send = (res, status, body, headers = {}) => { res.writeHead(status, {"Content-Type": "application/json", ...headers}); res.end(JSON.stringify(body)) }
async function read(req, most = 20000) {
  req.setEncoding("utf8")   // or a letter on the edge of two pieces breaks
  let text = ""
  for await (const piece of req) if ((text += piece).length > most) throw new Refused("Too long")
  try { return JSON.parse(text) ?? {} } catch { throw new Refused("Bad request") }
}
const same = (a, b) => timingSafeEqual(createHash("sha256").update(a).digest(), createHash("sha256").update(b).digest())

export const server = createServer(async (req, res) => {
  const url = new URL(req.url, "http://localhost"), path = url.pathname
  try {
    if (path.startsWith("/internal/")) {
      if (!env.INTERNAL_KEY || !same(req.headers["x-internal-key"] ?? "", env.INTERNAL_KEY)) return send(res, 404, {})
      const name = path.slice(10), answer = internal[`${req.method} ${name}`]
      if (!answer) return send(res, 404, {})
      const out = await answer(req, url.searchParams.get("user"), req.method === "POST" ? await read(req, name === "prefs" ? 300000 : undefined) : null)
      return send(res, 200, name === "session" ? out : {data: out})
    }
    if (path === "/api/auth/options") return send(res, 200, {google: !!setting("google"), open: open(), setup: isNew() && (Date.now() < setupEnds ? "open" : "closed")})
    const json = req.method === "POST" && req.headers["content-type"]?.startsWith("application/json")
    if (path === "/api/auth/setup" && json) {
      if (!isNew() || Date.now() > setupEnds) return send(res, 403, {message: "Mizly is already set up"})
      const origin = new URL(text((await read(req)).address)).origin
      if (new URL(origin).host !== req.headers["x-site-host"]) return send(res, 400, {message: "Bad request"})
      set("address", origin)
      await build()
      return send(res, 200, {}, inviteCookie(invite("Owner", "owner", 1)))
    }
    // The invite travels in a cookie, because Google sends people back here without it.
    if (path === "/api/auth/invite" && json) {
      const {token} = await read(req)
      if (!one("SELECT 1 FROM invite WHERE id = ? AND expires > ?", fingerprint(text(token)), Date.now())) return send(res, 404, {message: "This invite has expired or was already used"})
      return send(res, 200, {}, inviteCookie(token))
    }
    if (path.startsWith("/api/auth/")) return await better(req, res)
    send(res, 404, {})
  } catch (e) {
    if (e instanceof Refused) return send(res, path.startsWith("/internal/") ? 200 : 400, {error: e.message, message: e.message})
    console.error(e)
    if (!res.headersSent) send(res, 500, {message: "Something went wrong"})
  }
})
server.listen(Number(env.AUTH_PORT || 3001), "127.0.0.1")
process.on("SIGTERM", () => { server.close(); db.close(); process.exit(0) })
