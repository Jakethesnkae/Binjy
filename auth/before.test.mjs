// Someone who had this when it was called Binjy keeps their servers and settings.
import assert from "node:assert/strict"
import {createCipheriv, hkdfSync} from "node:crypto"
import {once} from "node:events"
import {existsSync, mkdtempSync, writeFileSync} from "node:fs"
import {tmpdir} from "node:os"
import {join} from "node:path"
import {DatabaseSync} from "node:sqlite"
import {test} from "node:test"

test("the old database moves to the new name", async () => {
  const data = mkdtempSync(join(tmpdir(), "wc-")), secret = "a secret", at = new DatabaseSync(join(data, "binjy.db"))
  const seal = text => { const c = createCipheriv("aes-256-gcm", Buffer.from(hkdfSync("sha256", secret, "", "binjy storage", 32)), Buffer.alloc(12)); return Buffer.concat([Buffer.alloc(12), c.update(text), c.final(), c.getAuthTag()]).toString("base64") }
  writeFileSync(join(data, "secret"), secret)
  at.exec(`CREATE TABLE setting (name TEXT PRIMARY KEY, value TEXT NOT NULL);
    CREATE TABLE connection (id TEXT PRIMARY KEY, person TEXT NOT NULL, type TEXT NOT NULL, name TEXT NOT NULL, url TEXT NOT NULL, token TEXT NOT NULL, user_id TEXT NOT NULL, account TEXT NOT NULL, UNIQUE (person, type, url))`)
  at.prepare("INSERT INTO setting VALUES ('google', ?), ('private', ?)").run(seal(`{"id":"g","secret":"s"}`), seal("true"))
  const token = seal("tok"); at.prepare("INSERT INTO connection VALUES ('c', 'p', 'plex', 'Attic', 'http://attic.id.home.binjy', ?, '', ''), ('d', 'p', 'emby', 'Broken', 'https://x.test', 'nonsense', '', '')").run(token)
  at.close()
  Object.assign(process.env, {AUTH_PORT: "0", INTERNAL_KEY: "k", DATA_DIR: data})
  const {server} = await import("./server.mjs")
  if (!server.listening) await once(server, "listening")
  const said = await (await fetch(`http://127.0.0.1:${server.address().port}/api/auth/options`)).json()
  assert.deepEqual([said.google, said.open], [true, false])
  const now = new DatabaseSync(join(data, "mizly.db")).prepare("SELECT url, token FROM connection ORDER BY id").all()
  assert.equal(now[0].url, "http://attic.id.home.mizly"); assert.notEqual(now[0].token, token); assert.equal(now[1].token, "nonsense")
  assert.ok(!existsSync(join(data, "binjy.db"))); server.close()
})
