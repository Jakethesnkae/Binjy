"""Watchcloud: browse, play and watch together across Plex, Jellyfin, Emby and Silo. Standard library only."""
import hashlib, hmac, json, math, os, re, secrets, shutil, threading, time
from concurrent.futures import ThreadPoolExecutor
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.error import HTTPError
from urllib.parse import parse_qs, urljoin, urlsplit
from urllib.request import urlopen

from servers import ID, connect, explain, load_servers, request

HERE = Path(__file__).parent
FILES = {"/": ("index.html", "text/html"), "/ui.js": ("ui.js", "text/javascript"), "/hls.js": ("hls.js", "text/javascript"),
         "/text.woff2": ("text.woff2", "font/woff2"), "/title.woff2": ("title.woff2", "font/woff2")}
CSP = ("default-src 'self'; style-src 'self' 'unsafe-inline'; media-src 'self' blob:; worker-src blob:; "
       "img-src 'self' data:; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
KEEP = 12 * 3600


class Denied(Exception):
    pass


class Hub:
    def __init__(self, servers, password):
        self.names = [s["name"] for s in servers]
        self.adapters = [connect(s) for s in servers]
        self.password = password
        self.cookie = hmac.new(password.encode(), b"watchcloud-session", hashlib.sha256).hexdigest()
        self.lock, self.login_lock = threading.Lock(), threading.Lock()
        # shortcut: rooms live in memory, so a restart ends them; store them if that ever matters
        self.plays, self.rooms = {}, {}

    def adapter(self, server, *ids):
        if not isinstance(server, int) or not 0 <= server < len(self.adapters) or not all(ID.fullmatch(str(i)) for i in ids):
            raise ValueError("Unknown server or item")
        return self.adapters[server]

    def gather(self, jobs):
        """jobs: [(server index, function)]. One failing server never hides the others."""
        def run(job):
            try:
                return job[0], job[1](), None
            except Exception as e:
                print(f"{self.names[job[0]]}: {e!r}", flush=True)
                return job[0], [], {"server": self.names[job[0]], "error": explain(e)}
        with ThreadPoolExecutor(12) as pool:
            done = list(pool.map(run, jobs))
        return done, [e for _, _, e in done if e]

    def tag(self, server, rows):
        return [{**r, "server": server, "serverName": self.names[server]} for r in rows]

    def home(self):
        found, errors = self.gather([(n, a.libraries) for n, a in enumerate(self.adapters)])
        libraries = [lib for n, rows, _ in found for lib in self.tag(n, rows)]
        jobs = [(n, job) for n, a in enumerate(self.adapters) for job in a.rows([lib for lib in libraries if lib["server"] == n])
                if not any(e["server"] == self.names[n] for e in errors)]
        found, more = self.gather(jobs)
        rows = [{"title": r["title"], "serverName": self.names[n], "items": self.tag(n, r["items"])}
                for n, group, _ in found for r in group if r["items"]]
        return {"libraries": libraries, "rows": rows, "errors": errors + more}

    def across(self, call):
        found, errors = self.gather([(n, lambda a=a: call(a)) for n, a in enumerate(self.adapters)])
        return {"items": [i for n, rows, _ in found for i in self.tag(n, rows)], "errors": errors}

    def library(self, server, id, kind, start):
        rows = self.adapter(server, id).items(id, kind, max(0, start), 60)
        return {"items": self.tag(server, rows), "more": len(rows) == 60}

    def prune(self):
        now = time.monotonic()
        for store in (self.plays, self.rooms):
            for key in [k for k, v in store.items() if now - v["used"] > KEEP]:
                del store[key]

    def play(self, server, id, audio, sub):
        adapter = self.adapter(server, id, *filter(None, (audio, sub)))
        device = secrets.token_hex(12)  # one per viewer, so two people never share or kill one conversion
        play = {**adapter.play(id, audio, sub, device), "server": server, "device": device, "used": time.monotonic()}
        key = secrets.token_urlsafe(24)
        with self.lock:
            self.prune()
            self.plays[key] = play
        return {"play": key, "url": f"/play/{key}{urlsplit(play['entry']).path}", "hls": play["hls"]}

    def get_play(self, key):
        with self.lock:
            play = self.plays.get(key)
            if not play:
                raise Denied
            play["used"] = time.monotonic()
            return play

    def new_room(self, server, id, title, audio, sub):
        self.adapter(server, id, *filter(None, (audio, sub)))
        key, now = secrets.token_urlsafe(16), time.monotonic()
        with self.lock:
            self.prune()
            self.rooms[key] = {"server": server, "id": id, "title": str(title)[:200], "audio": audio, "sub": sub,
                               "playing": False, "pos": 0.0, "at": now, "used": now, "members": {}}
        return {"room": key}

    def room(self, key):
        with self.lock:
            if key not in self.rooms:
                raise Denied
            return self.rooms[key]

    def sync(self, key, member, name, change):
        room, now = self.room(key), time.monotonic()
        with self.lock:
            if change:
                pos = float(change["pos"])
                if not math.isfinite(pos) or pos < 0:
                    raise ValueError("Bad position")
                room.update(playing=bool(change["playing"]), pos=pos, at=now)
            room["used"] = now
            room["members"] = {k: v for k, v in room["members"].items() if now - v[1] < 10}
            if member in room["members"] or len(room["members"]) < 50:
                room["members"][str(member)[:40]] = (str(name)[:30] or "Guest", now)
            return {"title": room["title"], "playing": room["playing"],
                    "pos": room["pos"] + (now - room["at"] if room["playing"] else 0),
                    "members": [n for n, _ in room["members"].values()]}


def rewrite_playlist(text, base, token):
    """Send absolute playlist addresses back through the hub, and never hand out the server token."""
    def local(url):
        if url.startswith(base["url"] + "/"):
            url = url[len(base["url"]):]
        return base["hub"] + url if url.startswith("/") else url
    text = re.sub(r'URI="([^"]*)"', lambda m: f'URI="{local(m[1])}"', text)
    lines = [line if line.startswith("#") or not line else local(line) for line in text.splitlines()]
    return "\n".join(lines).replace(token, "") + "\n"


def make_handler(hub):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass  # request paths hold play and room keys

        def reply(self, status, body, kind="application/json", extra=()):
            body = body if isinstance(body, bytes) else json.dumps(body).encode()
            self.send_response(status)
            headers = {"Content-Type": kind, "Content-Length": str(len(body)), "Cache-Control": "no-store",
                       "X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer",
                       "Content-Security-Policy": CSP, **dict(extra)}
            for k, v in headers.items():
                self.send_header(k, v)
            self.end_headers()
            self.wfile.write(body)

        def signed_in(self):
            cookies = dict(c.strip().split("=", 1) for c in self.headers.get("Cookie", "").split(";") if "=" in c)
            return hmac.compare_digest(cookies.get("hub", "").encode(), hub.cookie.encode())

        def guarded(self, work):
            try:
                work()
            except (BrokenPipeError, ConnectionResetError):
                pass
            except Denied:
                self.reply(404, {"error": "This link has expired"})
            except (KeyError, TypeError, ValueError) as e:
                self.reply(400, {"error": explain(e)})
            except OSError as e:
                print(repr(e), flush=True)
                self.reply(502, {"error": explain(e)})

        def do_GET(self):
            self.guarded(self.route_get)

        def do_POST(self):
            self.guarded(self.route_post)

        def route_get(self):
            url = urlsplit(self.path)
            q = {k: v[0] for k, v in parse_qs(url.query).items()}
            if url.path == "/healthz":
                return self.reply(200, b"ok", "text/plain")
            if url.path in FILES:
                name, kind = FILES[url.path]
                cache = [("Cache-Control", "max-age=604800")] if kind == "font/woff2" else []
                return self.reply(200, (HERE / name).read_bytes(), kind + "; charset=utf-8", cache)
            if url.path.startswith("/play/"):
                return self.stream(url)
            if not self.signed_in():
                return self.reply(401, {"error": "Sign in first"})
            if url.path == "/api/home":
                return self.reply(200, hub.home())
            if url.path == "/api/library":
                return self.reply(200, hub.library(int(q["server"]), q["id"], q["kind"], int(q.get("start", 0))))
            if url.path == "/api/search":
                return self.reply(200, hub.across(lambda a: a.search(q["q"])))
            if url.path == "/api/activity":
                return self.reply(200, hub.across(lambda a: a.playing()))
            if url.path == "/api/item":
                server = int(q["server"])
                return self.reply(200, hub.tag(server, [hub.adapter(server, q["id"]).item(q["id"])])[0])
            if url.path == "/poster":
                return self.poster(int(q["server"]), q["id"], "wide" in q)
            self.reply(404, {"error": "Not found"})

        def route_post(self):
            # Requiring JSON means another site can't post here with a plain form.
            size = int(self.headers.get("Content-Length", 0))
            if size > 10000 or not self.headers.get("Content-Type", "").startswith("application/json"):
                return self.reply(400, {"error": "Bad request"})
            d = json.loads(self.rfile.read(size))
            if self.path == "/api/login":
                return self.login(str(d["password"]))
            # Guests hold a room or play key and nothing else.
            if self.path == "/api/room":
                return self.reply(200, hub.sync(d["room"], d["member"], d["name"], d.get("set")))
            if self.path in ("/api/ping", "/api/stop"):
                play = hub.get_play(d["play"])
                getattr(hub.adapters[play["server"]], self.path[5:])(play)
                if self.path == "/api/stop":
                    with hub.lock:
                        hub.plays.pop(d["play"], None)
                return self.reply(200, {})
            if self.path == "/api/play" and d.get("room"):
                r = hub.room(d["room"])
                return self.reply(200, hub.play(r["server"], r["id"], r["audio"], r["sub"]))
            if not self.signed_in():
                return self.reply(401, {"error": "Sign in first"})
            if self.path == "/api/play":
                return self.reply(200, hub.play(d["server"], d["id"], d.get("audio"), d.get("sub")))
            if self.path == "/api/room/new":
                return self.reply(200, hub.new_room(d["server"], d["id"], d["title"], d.get("audio"), d.get("sub")))
            self.reply(404, {"error": "Not found"})

        def login(self, password):
            with hub.login_lock:  # one guess at a time, one second each, for everyone together
                if not hmac.compare_digest(password.encode(), hub.password.encode()):
                    time.sleep(1)
                    return self.reply(401, {"error": "Wrong password"})
            secure = "; Secure" if self.headers.get("X-Forwarded-Proto") == "https" else ""
            self.reply(200, {}, extra=[("Set-Cookie", f"hub={hub.cookie}; Path=/; Max-Age=2592000; HttpOnly; SameSite=Strict{secure}")])

        def poster(self, server, id, wide):
            adapter = hub.adapter(server, id)
            try:
                r = request(adapter.s["url"] + adapter.poster(id, wide), {**adapter.headers(), "Accept": "image/*"})
            except HTTPError as e:
                art = urljoin(adapter.s["url"], e.headers.get("Location", ""))
                if e.code not in (301, 302, 303, 307) or not art.startswith(("http://", "https://")):
                    raise
                r = urlopen(art, timeout=15)  # art kept elsewhere: fetched without the token
            with r:
                kind = r.headers.get_content_type()
                if not kind.startswith("image/") or "svg" in kind:
                    return self.reply(404, {"error": "No poster"})
                self.reply(200, r.read(), kind, [("Cache-Control", "private, max-age=86400")])

        def stream(self, url):
            _, _, key, rest = url.path.split("/", 3)
            play, path = hub.get_play(key), "/" + rest
            adapter = hub.adapters[play["server"]]
            if path == urlsplit(play["entry"]).path:
                target = play["entry"]  # the stored query, so a guest can't point it at another title
            elif play["prefix"] and path.lower().startswith(play["prefix"].lower()) and not re.search(r"\.\.|%|\\|//", path):
                target = path + (f"?{url.query}" if url.query else "")
            else:
                raise Denied
            headers = {**adapter.headers(play["device"]), "Accept": "*/*"}
            if self.headers.get("Range"):
                headers["Range"] = self.headers["Range"]
            try:
                r = request(adapter.s["url"] + target, headers, timeout=60)
            except HTTPError as e:
                return self.reply(e.code if e.code >= 400 else 502, {"error": explain(e)})
            with r:
                kind = r.headers.get("Content-Type", "application/octet-stream")
                if path.endswith(".m3u8"):
                    text = rewrite_playlist(r.read().decode(), {"url": adapter.s["url"], "hub": f"/play/{key}"}, adapter.s["token"])
                    return self.reply(200, text.encode(), "application/vnd.apple.mpegurl")
                self.send_response(r.status)
                self.send_header("Content-Type", kind if kind.startswith(("video/", "audio/")) else "application/octet-stream")
                for h in ("Content-Length", "Content-Range", "Accept-Ranges"):
                    if r.headers.get(h):
                        self.send_header(h, r.headers[h])
                self.send_header("X-Content-Type-Options", "nosniff")
                self.end_headers()
                try:
                    shutil.copyfileobj(r, self.wfile, 256 * 1024)
                except OSError:
                    self.close_connection = True  # headers are out: an error reply now would corrupt the video

    return Handler


if __name__ == "__main__":
    password = os.environ.get("DASH_PASSWORD", "")
    if len(password) < 12:
        raise SystemExit("Set DASH_PASSWORD to at least 12 characters")
    try:
        servers = load_servers(os.environ.get("SERVERS", ""))
    except ValueError as e:
        raise SystemExit(f"SERVERS is not valid: {e}")
    port = int(os.environ.get("PORT", 8000))
    print(f"Watchcloud on port {port}", flush=True)
    ThreadingHTTPServer(("", port), make_handler(Hub(servers, password))).serve_forever()
