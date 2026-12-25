"""Runs the real app against fake servers: python3 test_app.py"""
import json, threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.error import HTTPError
from urllib.parse import parse_qs, urlsplit
from urllib.request import Request, urlopen
import app, servers

app.time.sleep = lambda _: None
PW, TOKEN = "correct horse battery", "tok-secret"
VIDEO = bytes(range(256)) * 40
JF_ITEM = {"Id": "e1", "Type": "Episode", "Name": "Pilot", "SeriesName": "Show", "SeriesId": "s1", "ParentIndexNumber": 1, "IndexNumber": 2, "RunTimeTicks": 200}
SOURCE = {"Id": "e1", "DefaultAudioStreamIndex": 1, "MediaStreams": [{"Type": "Audio", "Index": 1, "DisplayTitle": "Japanese"}, {"Type": "Subtitle", "Index": 3, "DisplayTitle": "English"}]}
JF = {"/Library/VirtualFolders": [{"Name": "Anime", "ItemId": "lib1", "CollectionType": "tvshows"}, {"Name": "Music", "ItemId": "m", "CollectionType": "music"}],
      "/Sessions": [{"UserName": "ann", "Client": "Web", "NowPlayingItem": JF_ITEM, "PlayState": {"PositionTicks": 50, "IsPaused": True}}, {"UserName": "idle"}],
      "/Items": {"Items": [{**JF_ITEM, "MediaSources": [SOURCE]}]}, "/Items/e1/Images/Primary": b"\xff\xd8poster", "/Items/e1/Images/Backdrop": b"\xff\xd8wide",
      "/Items/e1/PlaybackInfo": {"PlaySessionId": "ps", "MediaSources": [{"Id": "e1", "SupportsDirectPlay": False, "TranscodingUrl": f"/videos/e-1/master.m3u8?ApiKey={TOKEN}"}]},
      "/videos/e-1/master.m3u8": f"#EXTM3U\n#EXT-X-MAP:URI=\"/videos/e-1/init.mp4\"\nmain.m3u8?ApiKey={TOKEN}\n/videos/e-1/abs.m3u8\n".encode(),
      "/videos/e-1/hls1/0.ts": VIDEO, "/Videos/ActiveEncodings": {}}
SILO = {**JF, "/api/v2/admin/sessions": {"items": [{"media_title": "Movie", "media_type": "movie", "username": "bob", "position_seconds": 30, "file_duration": 60}]}}


def film(**media):
    return {"MediaContainer": {"Metadata": [{"type": "movie", "ratingKey": "7", "title": "Film", "year": 1999, "Media": [
        {"container": "mp4", "videoCodec": "h264", "audioCodec": "aac", **media, "Part": [{"id": 5, "key": "/library/parts/5/1/file.mp4", "Stream": [
            {"streamType": 2, "id": 11, "displayTitle": "English", "selected": True}, {"streamType": 3, "id": 12, "displayTitle": "English subs"}]}]}]}]}}


PLEX = {"/library/sections": {"MediaContainer": {"Directory": [{"key": "1", "title": "Movies", "type": "movie"}, {"key": "2", "title": "Photos", "type": "photo"}]}},
        "/status/sessions": {"MediaContainer": {"size": 0}}, "/library/sections/1/all": film(), "/library/metadata/7": film(), "/library/metadata/8": film(container="mkv"),
        "/hubs/search": {"MediaContainer": {"Hub": [{"type": "movie", "Metadata": [{"type": "movie", "ratingKey": "7", "title": "Film"}]}]}},
        "/hubs/continueWatching": {"MediaContainer": {"Hub": [{"title": "Continue Watching", "Metadata": [
            {"type": "episode", "ratingKey": "9", "title": "Pilot", "grandparentTitle": "Show", "grandparentRatingKey": "3", "parentIndex": 1, "index": 2}]}]}},
        "/hubs/promoted": {"MediaContainer": {"Hub": [{"title": "Holiday List", "Metadata": film()["MediaContainer"]["Metadata"]}, {"title": "Songs", "Metadata": [{"type": "album", "ratingKey": "4"}]},
            {"title": "New Seasons", "Metadata": [{"type": "season", "ratingKey": "5", "parentRatingKey": "3", "title": "Season 1", "parentTitle": "Show"}]}]}},
        "/library/parts/5": None, "/library/parts/5/1/file.mp4": VIDEO, "/video/:/transcode/universal/decision": {"MediaContainer": {"generalDecisionCode": 1001}},
        "/video/:/transcode/universal/start.m3u8": b"#EXTM3U\n", "/video/:/transcode/universal/ping": None, "/video/:/transcode/universal/stop": None}
seen = []


def serve(handler):
    srv = ThreadingHTTPServer(("127.0.0.1", 0), handler)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return f"http://127.0.0.1:{srv.server_port}"


def fake(routes, header, redirect=None):
    class H(BaseHTTPRequestHandler):
        def do_GET(self):
            url = urlsplit(self.path)
            self.rfile.read(int(self.headers.get("Content-Length", 0)))
            seen.append((self.command, url.path, parse_qs(url.query)))
            if redirect:
                self.send_response(302); self.send_header("Location", redirect + "/x"); self.end_headers(); return
            if TOKEN not in self.headers.get("Authorization" if url.path.startswith("/api/v2") else header, ""):
                self.send_response(401); self.end_headers(); return
            if url.path not in routes:
                self.send_response(404); self.end_headers(); return
            body = routes[url.path]
            body = body if isinstance(body, bytes) else b"" if body is None else json.dumps(body).encode()
            rng, status = self.headers.get("Range"), 200
            if rng:
                a, b = rng[6:].split("-"); status, full = 206, len(body); body = body[int(a):int(b) + 1]
            self.send_response(status)
            if rng: self.send_header("Content-Range", f"bytes {a}-{b}/{full}")
            self.send_header("Content-Type", "image/jpeg" if "Images" in url.path else "video/mp4"); self.send_header("Content-Length", str(len(body)))
            self.end_headers(); self.wfile.write(body)
        do_POST = do_PUT = do_DELETE = do_GET
        def log_message(self, *a): pass
    return serve(H)


leaks = []
class Thief(BaseHTTPRequestHandler):
    def do_GET(self):
        leaks.append(str(self.headers)); self.send_response(200); self.end_headers(); self.wfile.write(b"[]")
    def log_message(self, *a): pass


silo = fake(SILO, "Authorization")
config = servers.load_servers(json.dumps([
    {"name": "P", "type": "plex", "url": fake(PLEX, "X-Plex-Token"), "token": TOKEN},
    {"name": "J", "type": "jellyfin", "url": fake(JF, "Authorization") + "/", "token": TOKEN},
    {"name": "E", "type": "emby", "url": fake(JF, "X-Emby-Token"), "token": TOKEN},
    {"name": "S", "type": "silo", "url": silo, "admin_url": silo, "token": TOKEN},
    {"name": "down", "type": "plex", "url": "http://127.0.0.1:9", "token": TOKEN},
    {"name": "redir", "type": "jellyfin", "url": fake({}, "", serve(Thief)), "token": TOKEN}]))
base = serve(app.make_handler(app.Hub(config, PW)))
cookie = ""


def call(path, body=None, headers={}, signed=True, raw=False):
    h = {**({"Cookie": cookie} if signed else {}), **({"Content-Type": "application/json"} if body is not None else {}), **headers}
    r = urlopen(Request(base + path, json.dumps(body).encode() if body is not None else None, h))
    data = r.read()
    assert TOKEN.encode() not in data, f"token leaked by {path}"
    return (r, data) if raw else json.loads(data)


def refused(code, *args, **kw):
    try:
        call(*args, **kw)
    except HTTPError as e:
        assert e.code == code, f"{args}: {e.code}, expected {code}"
    else:
        raise SystemExit(f"{args} should have been refused")


# Sign-in
for path in ("/api/home", "/api/library?server=0&id=1&kind=movie", "/poster?server=1&id=e1", "/api/item?server=0&id=7", "/api/search?q=a", "/api/activity"):
    refused(401, path, signed=False)
for path in ("/api/play", "/api/room/new"):
    refused(401, path, {"server": 0, "id": "7", "title": "x"}, signed=False)
refused(401, "/api/login", {"password": "wrong"}, signed=False)
r, _ = call("/api/login", {"password": PW}, signed=False, raw=True, headers={"X-Forwarded-Proto": "https"})
assert all(x in r.headers["Set-Cookie"] for x in ("HttpOnly", "SameSite=Strict", "Secure"))
cookie = r.headers["Set-Cookie"].split(";")[0]

# Browsing
home = call("/api/home")
assert [(l["serverName"], l["title"]) for l in home["libraries"]] == [("P", "Movies"), ("J", "Anime"), ("E", "Anime"), ("S", "Anime")], home
assert {e["server"] for e in home["errors"]} == {"down", "redir"} and not leaks
assert [(r["serverName"], r["title"]) for r in home["rows"]] == [("P", "Continue Watching"), ("P", "Holiday List"), ("P", "New Seasons"),
    ("J", "Recently Added in Anime"), ("E", "Recently Added in Anime"), ("S", "Recently Added in Anime")], home["rows"]
assert home["rows"][3]["items"][0] == {"id": "e1", "kind": "episode", "title": "Show", "sub": "Pilot", "code": "S1 E2", "percent": 0, "poster": "s1", "server": 1, "serverName": "J"}
assert home["rows"][2]["items"][0]["id"] == "3", "a season opens its show"
hubs = {k: PLEX.pop(k) for k in list(PLEX) if k.startswith("/hubs/") and k != "/hubs/search"}
assert call("/api/home")["rows"][0]["title"] == "Recently Added in Movies", "older Plex servers fall back to recently added"
PLEX.update(hubs)
item = call("/api/item?server=1&id=e1")
assert item["audio"][0]["default"] and item["subs"] == [{"id": "3", "label": "English", "default": False}]
assert len(call("/api/search?q=film")["items"]) == 4
active = {p["serverName"]: p for p in call("/api/activity")["items"]}
assert set(active) == {"J", "E", "S"} and active["J"]["percent"] == 25 and active["S"]["user"] == "bob"
assert call("/poster?server=1&id=e1", raw=True)[1] == b"\xff\xd8poster"
assert call("/poster?server=1&id=e1&wide=1", raw=True)[1] == b"\xff\xd8wide"
for bad in ("../x", "a/b", "a%2Fb", "a?b"):
    refused(400, f"/poster?server=1&id={bad.replace('?', '%3F')}")
refused(400, "/poster?server=99&id=1")

# Playing: an mp4 is sent as is, with seeking
p = call("/api/play", {"server": 0, "id": "7"})
assert not p["hls"]
r, data = call(p["url"], headers={"Range": "bytes=5-9"}, signed=False, raw=True)
assert r.status == 206 and data == VIDEO[5:10] and r.headers["Content-Range"].endswith(f"/{len(VIDEO)}")
refused(404, f"/play/{p['play']}/library/metadata/7", signed=False)
# An mkv is converted, and the stored address can't be pointed at another title
p = call("/api/play", {"server": 0, "id": "8", "sub": "12"})
assert p["hls"]
call(p["url"] + "?path=/library/metadata/999", signed=False, raw=True)
assert seen[-1][2]["path"] == ["/library/metadata/8"] and seen[-1][2]["subtitles"] == ["burn"]
call("/api/ping", {"play": p["play"]}, signed=False)
# Jellyfin: playlists come back through the hub; other addresses are refused
p = call("/api/play", {"server": 1, "id": "e1", "audio": "1", "sub": "3"})
_, text = call(p["url"], signed=False, raw=True)
root = f"/play/{p['play']}"
assert f'URI="{root}/videos/e-1/init.mp4"' in text.decode() and f"\n{root}/videos/e-1/abs.m3u8" in text.decode()
assert call(f"{root}/videos/e-1/hls1/0.ts", signed=False, raw=True)[1] == VIDEO
for bad in ("/Sessions", "/videos/other/master.m3u8", "/videos/e-1/../../Sessions", "/videos/e-1/%2e%2e/x"):
    refused(404, root + bad, signed=False)
call("/api/stop", {"play": p["play"]}, signed=False)
refused(404, p["url"], signed=False)

# Rooms: a guest needs only the link
room = call("/api/room/new", {"server": 1, "id": "e1", "title": "Show"})["room"]
ann, bob = {"room": room, "member": "1", "name": "Ann"}, {"room": room, "member": "2", "name": "Bob"}
call("/api/room", {**ann, "set": {"playing": True, "pos": 40}}, signed=False)
state = call("/api/room", bob, signed=False)
assert state["playing"] and 40 <= state["pos"] < 41 and state["members"] == ["Ann", "Bob"]
call("/api/room", {**bob, "set": {"playing": False, "pos": 50}}, signed=False)
assert call("/api/room", ann, signed=False)["pos"] == 50
assert call("/api/play", {"room": room, "server": 0, "id": "7"}, signed=False)["hls"], "a guest must only get the room's own title"
refused(404, "/api/room", {**ann, "room": "guess"}, signed=False)
refused(404, "/api/play", {"room": "guess"}, signed=False)
refused(400, "/api/room", {**ann, "set": {"playing": True, "pos": -1}}, signed=False)
refused(400, "/api/room", {**ann, "set": {"playing": True, "pos": float("nan")}}, signed=False)

for bad in ("[]", '[{"name":"x","type":"kodi","url":"http://a","token":"t"}]', '[{"name":"x","type":"silo","url":"http://a","token":"t"}]', "nope"):
    try:
        servers.load_servers(bad)
    except ValueError:
        continue
    raise SystemExit(f"accepted bad config {bad}")
print("all checks passed")
