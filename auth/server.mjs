// Watchcloud's accounts, run by Better Auth. The Go server starts this and is the only thing that can reach it.
import {createHash, randomBytes} from "node:crypto"
import {existsSync, mkdirSync, readFileSync, writeFileSync} from "node:fs"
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
const publicURL = new URL(env.PUBLIC_URL || "http://localhost:8000").origin
const data = env.DATA_DIR || "data"
mkdirSync(data, {recursive: true, mode: 0o700})

function secret() {
  const file = join(data, "secret")
  if (!existsSync(file)) writeFileSync(file, randomBytes(32).toString("hex"), {mode: 0o600})
  return readFileSync(file, "utf8")
}

if (!env.GOOGLE_CLIENT_ID !== !env.GOOGLE_CLIENT_SECRET) throw Error("Sign-in with Google needs both GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET")
const social = env.GOOGLE_CLIENT_ID ? {google: {clientId: env.GOOGLE_CLIENT_ID, clientSecret: env.GOOGLE_CLIENT_SECRET, prompt: "select_account"}} : {}

const mailer = env.SMTP_URL && nodemailer.createTransport(env.SMTP_URL)
async function mail(to, subject, text) {
  if (mailer) await mailer.sendMail({from: env.MAIL_FROM, to, subject, text})
  else console.log(`No email server is set up, so pass this on yourself.\nTo ${to}: ${text}`)
}
if (mailer && !env.MAIL_FROM) throw Error("SMTP_URL also needs MAIL_FROM")

const db = new DatabaseSync(join(data, "watchcloud.db"))
db.exec("PRAGMA journal_mode = WAL; PRAGMA foreign_keys = ON; CREATE TABLE IF NOT EXISTS invite (id TEXT PRIMARY KEY, note TEXT NOT NULL, role TEXT NOT NULL, expires INTEGER NOT NULL)")

// Only a fingerprint of an invite is stored, so a copy of the database can't be used to join.
const fingerprint = token => createHash("sha256").update(token).digest("hex")
function invite(note, role) {
  const token = randomBytes(18).toString("base64url")
  db.prepare("INSERT INTO invite VALUES (?, ?, ?, ?)").run(fingerprint(token), note, role, Date.now() + 7 * 86400e3)
  return `${publicURL}/#/invite/${token}`
}
const cookie = (headers, name) => (headers?.get("cookie") ?? "").split("; ").find(c => c.startsWith(name + "="))?.slice(name.length + 1) ?? ""

export const auth = betterAuth({
  appName: "Watchcloud",
  baseURL: publicURL,
  secret: secret(),
  database: db,
  socialProviders: social,
  emailAndPassword: {
    enabled: true, minPasswordLength: 10, revokeSessionsOnPasswordReset: true,
    sendResetPassword: ({user, token}) => mail(user.email, "Reset your Watchcloud password", `Choose a new password here: ${publicURL}/#/reset/${token}\nIf you didn't ask for this, ignore it.`),
  },
  ...(mailer && {emailVerification: {sendOnSignUp: true, sendVerificationEmail: ({user, url}) => mail(user.email, "Confirm your email for Watchcloud", `Confirm your email here: ${url}`)}}),
  plugins: [username()],
  disabledPaths: ["/is-username-available"],
  user: {additionalFields: {role: {type: "string", input: false, defaultValue: "member"}}},
  onAPIError: {errorURL: publicURL + "/"},
  rateLimit: {enabled: true},
  advanced: {ipAddress: {ipAddressHeaders: ["x-client-ip"]}},
  databaseHooks: {user: {create: {before: async (user, ctx) => {
    // Every way of joining ends here: password and Google. Using an invite deletes it, so it works once.
    const found = db.prepare("DELETE FROM invite WHERE id = ? AND expires > ? RETURNING role").get(fingerprint(cookie(ctx?.headers ?? ctx?.request?.headers, "invite")), Date.now())
    if (!found) throw new APIError("FORBIDDEN", {code: "INVITE_NEEDED", message: "You need an invite link to join"})
    return {data: {...user, role: found.role}}
  }}}},
})
await (await getMigrations(auth.options)).runMigrations()

db.prepare("DELETE FROM invite WHERE expires <= ?").run(Date.now())
if (!db.prepare("SELECT 1 FROM user").get()) {
  db.exec("DELETE FROM invite")
  console.log(`\nNo accounts yet. Create the owner account here, within a week:\n${invite("Owner", "owner")}\n`)
}

const people = () => ({
  people: db.prepare("SELECT id, name, email, role FROM user ORDER BY createdAt").all(),
  invites: db.prepare("SELECT id, note FROM invite WHERE expires > ? ORDER BY expires").all(Date.now()),
})
const internal = {
  "GET /internal/session": async req => {
    const found = await auth.api.getSession({headers: fromNodeHeaders(req.headers)})
    return found && {id: found.user.id, name: found.user.name, role: found.user.role}
  },
  "GET /internal/people": people,
  // Go has already checked that the owner is asking.
  "POST /internal/people": async (req, d) => {
    if (typeof d?.invite === "string") return {...{link: invite(d.invite.trim().slice(0, 60) || "Guest", "member")}, ...people()}
    if (typeof d?.cancel === "string") db.prepare("DELETE FROM invite WHERE id = ? AND role = 'member'").run(d.cancel)
    if (typeof d?.remove === "string" && db.prepare("SELECT 1 FROM user WHERE id = ? AND role = 'member'").get(d.remove)) {
      const {internalAdapter} = await auth.$context
      await internalAdapter.deleteUserSessions(d.remove)
      await internalAdapter.deleteUser(d.remove)
    }
    return people()
  },
}

const send = (res, status, body, headers = {}) => { res.writeHead(status, {"Content-Type": "application/json", ...headers}); res.end(JSON.stringify(body)) }
async function body(req) {
  let text = ""
  for await (const piece of req) if ((text += piece).length > 10000) throw Error("too long")
  return JSON.parse(text || "null")
}
const better = toNodeHandler(auth)
export const server = createServer(async (req, res) => {
  const path = req.url.split("?")[0]
  try {
    if (path === "/api/auth/options") return send(res, 200, {google: !!social.google})
    // The invite travels in a cookie, because Google sends people back here without it.
    if (path === "/api/auth/invite" && req.method === "POST" && req.headers["content-type"]?.startsWith("application/json")) {
      const {token} = await body(req)
      if (typeof token !== "string" || !db.prepare("SELECT 1 FROM invite WHERE id = ? AND expires > ?").get(fingerprint(token), Date.now())) return send(res, 404, {message: "This invite has expired or was already used"})
      return send(res, 200, {}, {"Set-Cookie": `invite=${token}; Path=/api/auth; Max-Age=3600; HttpOnly; SameSite=Lax${publicURL.startsWith("https:") ? "; Secure" : ""}`})
    }
    if (path.startsWith("/api/auth/")) return await better(req, res)
    const answer = internal[`${req.method} ${path}`]
    if (!answer) return send(res, 404, {message: "Not found"})
    send(res, 200, await answer(req, req.method === "POST" ? await body(req) : null))
  } catch (e) {
    console.error(e)
    if (!res.headersSent) send(res, 500, {message: "Something went wrong"})
  }
})
server.listen(Number(env.AUTH_PORT || 3001), "127.0.0.1")
process.on("SIGTERM", () => { server.close(); db.close(); process.exit(0) })
