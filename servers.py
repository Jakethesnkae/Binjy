"""Adapters that give Plex, Jellyfin, Emby and Silo one shape."""
import json, re
from urllib.error import HTTPError
from urllib.parse import quote, urlencode
from urllib.request import HTTPRedirectHandler, Request, build_opener

TYPES = {"plex", "jellyfin", "emby", "silo"}
ID = re.compile(r"[\w-]{1,128}")
MAX_KBPS = 12000


class NoRedirect(HTTPRedirectHandler):
    # urllib would resend the server token to whatever host it is redirected to.
    def redirect_request(self, *args):
        return None


OPENER = build_opener(NoRedirect)


def load_servers(raw):
    servers = json.loads(raw)
    if not isinstance(servers, list) or not servers:
        raise ValueError("SERVERS must be a non-empty JSON list")
    for s in servers:
        need = ["name", "type", "url", "token"] + (["admin_url"] if s.get("type") == "silo" else [])
        missing = [k for k in need if not s.get(k)]
        if missing:
            raise ValueError(f"server {s.get('name', '?')!r} is missing {', '.join(missing)}")
        if s["type"] not in TYPES:
            raise ValueError(f"server {s['name']!r} has unknown type {s['type']!r}")
        for k in ("url", "admin_url"):
            if k in s and not s[k].startswith(("http://", "https://")):
                raise ValueError(f"server {s['name']!r}: {k} must start with http:// or https://")
            if k in s:
                s[k] = s[k].rstrip("/")
    return servers


def request(url, headers, method="GET", body=None, timeout=15):
    data = json.dumps(body).encode() if body is not None else None
    extra = {"Content-Type": "application/json"} if data else {}
    return OPENER.open(Request(url, data, {"Accept": "application/json", **extra, **headers}, method=method), timeout=timeout)


def fetch(*args, **kwargs):
    with request(*args, **kwargs) as r:
        raw = r.read()
        return json.loads(raw) if raw else None


def percent(position, duration):
    return min(100, round(100 * position / duration)) if position and duration else 0


def card(id, kind, title, sub="", poster=None, code="", percent=0):
    return {"id": str(id), "kind": kind, "title": title or "Unknown", "sub": str(sub or ""), "code": code, "percent": percent, "poster": str(poster or id)}


def episode_code(season, episode):
    return f"S{season} E{episode}" if season is not None and episode is not None else ""


def recent_rows(adapter, libraries):
    """One job per library, so a broken library never hides the others."""
    return [lambda lib=lib: [{"title": f"Recently Added in {lib['title']}", "items": adapter.recent(lib["id"], lib["kind"])}]
            for lib in libraries]


class Plex:
    def __init__(self, s):
        self.s = s

    def headers(self, device="watchcloud"):
        return {"X-Plex-Token": self.s["token"], "X-Plex-Client-Identifier": device,
                "X-Plex-Product": "Watchcloud", "X-Plex-Platform": "Chrome"}

    def get(self, path, device="watchcloud", /, **query):  # "path" is also a Plex query name
        return fetch(f"{self.s['url']}{path}?{urlencode(query)}", self.headers(device))["MediaContainer"]

    def card(self, m):
        if m.get("type") == "episode":
            return card(m["ratingKey"], "episode", m.get("grandparentTitle"), m.get("title"), m.get("grandparentRatingKey"),
                        episode_code(m.get("parentIndex"), m.get("index")), percent(m.get("viewOffset"), m.get("duration")))
        if m.get("type") == "season":
            return card(m["parentRatingKey"], "show", m.get("parentTitle"), m.get("title"), m["ratingKey"])
        return card(m["ratingKey"], m.get("type"), m.get("title"), m.get("year"), percent=percent(m.get("viewOffset"), m.get("duration")))

    def libraries(self):
        return [{"id": d["key"], "title": d["title"], "kind": d["type"]}
                for d in self.get("/library/sections").get("Directory", []) if d["type"] in ("movie", "show")]

    def rows(self, libraries):
        return [lambda: self.hubs("/hubs/continueWatching"),
                lambda: self.hubs("/hubs/promoted") or [r for job in recent_rows(self, libraries) for r in job()]]

    def hubs(self, path):
        """The rows Plex shows on its own home page, collections included."""
        try:
            hubs = self.get(path, count=20).get("Hub", [])
        except HTTPError as e:
            if e.code == 404:  # older Plex versions
                return []
            raise
        rows = [{"title": h["title"], "items": [self.card(m) for m in h.get("Metadata", [])
                                                if m.get("type") in ("movie", "show", "season", "episode")]} for h in hubs]
        return [r for r in rows if r["items"]]

    def items(self, library, kind, start, size):
        return self.section(library, 1 if kind == "movie" else 2, "titleSort", start, size)

    def recent(self, library, kind):
        return self.section(library, 1 if kind == "movie" else 4, "addedAt:desc", 0, 20)

    def section(self, library, type, sort, start, size):
        rows = self.get(f"/library/sections/{library}/all", type=type, sort=sort,
                        **{"X-Plex-Container-Start": start, "X-Plex-Container-Size": size})
        return [self.card(m) for m in rows.get("Metadata", [])]

    def search(self, text):
        hubs = self.get("/hubs/search", query=text, limit=20).get("Hub", [])
        return [self.card(m) for h in hubs if h.get("type") in ("movie", "show") for m in h.get("Metadata", [])]

    def item(self, id):
        m = self.get(f"/library/metadata/{id}")["Metadata"][0]
        out = {**self.card(m), "overview": m.get("summary", ""), "resume": m.get("viewOffset", 0) / 1000,
               "episodes": [], "audio": [], "subs": []}
        if m["type"] == "show":
            out["episodes"] = [{"id": e["ratingKey"], "season": e.get("parentIndex"), "episode": e.get("index"),
                                "title": e.get("title", "")}
                               for e in self.get(f"/library/metadata/{id}/allLeaves").get("Metadata", [])]
        elif m.get("Media"):
            for t in m["Media"][0]["Part"][0].get("Stream", []):
                kind = {2: "audio", 3: "subs"}.get(t["streamType"])
                if kind:
                    out[kind].append({"id": str(t["id"]), "label": t.get("extendedDisplayTitle") or t.get("displayTitle", "?"),
                                      "default": bool(t.get("selected"))})
        return out

    def poster(self, id, wide):
        width, height, art = (1280, 720, "art") if wide else (300, 450, "thumb")
        return "/photo/:/transcode?" + urlencode({"width": width, "height": height, "minSize": 1, "upscale": 1,
                                                  "url": f"/library/metadata/{id}/{art}"})

    def play(self, id, audio, sub, device):
        media = self.get(f"/library/metadata/{id}")["Metadata"][0]["Media"][0]
        part = media["Part"][0]
        tracks = [t for t in part.get("Stream", []) if t["streamType"] == 2]
        # Plex has no per-play track choice: it remembers the choice on the token owner's account.
        choice = {**({"audioStreamID": audio} if audio else {}), "subtitleStreamID": sub or 0}
        fetch(f"{self.s['url']}/library/parts/{part['id']}?{urlencode(choice)}", self.headers(device), method="PUT")
        first_audio = not audio or not tracks or str(tracks[0]["id"]) == audio
        if (media.get("container") == "mp4" and media.get("videoCodec") == "h264" and media.get("audioCodec") in ("aac", "mp3")
                and "10" not in media.get("videoProfile", "") and first_audio and not sub):
            return {"entry": part["key"], "prefix": None, "hls": False}
        query = {
            "path": f"/library/metadata/{id}", "mediaIndex": 0, "partIndex": 0, "protocol": "hls", "fastSeek": 1,
            "directPlay": 0, "directStream": 1, "directStreamAudio": 1, "subtitles": "burn" if sub else "none",
            "maxVideoBitrate": MAX_KBPS, "videoQuality": 100, "videoResolution": "1920x1080", "hasMDE": 1,
            "session": device, "X-Plex-Client-Profile-Extra":
                "add-transcode-target(type=videoProfile&context=streaming&protocol=hls&container=mpegts&videoCodec=h264&audioCodec=aac)"
                "+add-limitation(scope=videoCodec&scopeName=h264&type=upperBound&name=video.bitDepth&value=8)"}
        decision = self.get("/video/:/transcode/universal/decision", device, **query)
        if int(decision.get("generalDecisionCode", 1000)) >= 2000:
            raise ValueError(decision.get("generalDecisionText", "Plex refused to play this"))
        return {"entry": "/video/:/transcode/universal/start.m3u8?" + urlencode(query),
                "prefix": f"/video/:/transcode/universal/session/{device}/", "hls": True, "session": device}

    def ping(self, play):
        if play.get("session"):
            request(f"{self.s['url']}/video/:/transcode/universal/ping?session={play['session']}", self.headers(play["device"])).close()

    def stop(self, play):
        if play.get("session"):
            request(f"{self.s['url']}/video/:/transcode/universal/stop?session={play['session']}", self.headers(play["device"])).close()

    def playing(self):
        return [{**self.card(m), "user": m.get("User", {}).get("title", ""), "device": m.get("Player", {}).get("product", ""),
                 "paused": m.get("Player", {}).get("state") == "paused",
                 "percent": percent(m.get("viewOffset"), m.get("duration"))}
                for m in self.get("/status/sessions").get("Metadata", []) if m.get("ratingKey")]


# What a browser can play as is. Everything else becomes H.264/AAC, with subtitles drawn into the picture.
BROWSER = {
    "MaxStreamingBitrate": MAX_KBPS * 1000,
    "DirectPlayProfiles": [{"Type": "Video", "Container": "mp4,m4v", "VideoCodec": "h264", "AudioCodec": "aac,mp3"}],
    "TranscodingProfiles": [{"Type": "Video", "Container": "ts", "Protocol": "hls", "Context": "Streaming",
                             "VideoCodec": "h264", "AudioCodec": "aac", "MaxAudioChannels": "2",
                             "MinSegments": 1, "BreakOnNonKeyFrames": False}],
    "CodecProfiles": [
        {"Type": "Video", "Codec": "h264", "Conditions": [
            {"Condition": "LessThanEqual", "Property": "VideoBitDepth", "Value": "8", "IsRequired": False}]},
        {"Type": "VideoAudio", "Conditions": [
            {"Condition": "Equals", "Property": "IsSecondaryAudio", "Value": "false", "IsRequired": False}]}],
    "SubtitleProfiles": [{"Format": f, "Method": "Encode"}
                         for f in ("ass", "ssa", "srt", "subrip", "vtt", "webvtt", "mov_text", "pgssub", "pgs", "dvdsub", "dvbsub")],
    "ContainerProfiles": [],
}


class EmbyFamily:
    def __init__(self, s):
        self.s = s

    def headers(self, device="watchcloud"):
        who = f'MediaBrowser Client="Watchcloud", Device="Browser", DeviceId="{device}", Version="2.0"'
        # Jellyfin is dropping X-Emby-Token; Emby expects it.
        if self.s["type"] == "emby":
            return {"X-Emby-Token": self.s["token"], "X-Emby-Authorization": who}
        return {"Authorization": f'{who}, Token="{self.s["token"]}"'}

    def get(self, path, **query):
        return fetch(f"{self.s['url']}{path}?{urlencode(query)}", self.headers())

    def card(self, i):
        if i.get("Type") == "Episode":
            return card(i["Id"], "episode", i.get("SeriesName"), i.get("Name"), i.get("SeriesId"),
                        episode_code(i.get("ParentIndexNumber"), i.get("IndexNumber")))
        return card(i["Id"], "show" if i.get("Type") == "Series" else "movie", i.get("Name"), i.get("ProductionYear"))

    def libraries(self):
        kinds = {"movies": "movie", "tvshows": "show"}
        return [{"id": f["ItemId"], "title": f["Name"], "kind": kinds[f["CollectionType"]]}
                for f in self.get("/Library/VirtualFolders") if f.get("CollectionType") in kinds]

    def rows(self, libraries):
        return recent_rows(self, libraries)

    def list(self, **query):
        return [self.card(i) for i in self.get("/Items", Recursive="true", **query)["Items"]]

    def items(self, library, kind, start, size):
        return self.list(ParentId=library, IncludeItemTypes="Movie" if kind == "movie" else "Series",
                         SortBy="SortName", SortOrder="Ascending", StartIndex=start, Limit=size)

    def recent(self, library, kind):
        return self.list(ParentId=library, IncludeItemTypes="Movie" if kind == "movie" else "Episode",
                         SortBy="DateCreated", SortOrder="Descending", Limit=20)

    def search(self, text):
        return self.list(SearchTerm=text, IncludeItemTypes="Movie,Series", Limit=20)

    def item(self, id):
        i = self.get("/Items", Ids=id, Fields="Overview,MediaSources,MediaStreams")["Items"][0]
        out = {**self.card(i), "overview": i.get("Overview", ""), "resume": 0, "episodes": [], "audio": [], "subs": []}
        if out["kind"] == "show":
            out["episodes"] = [{"id": e["Id"], "season": e.get("ParentIndexNumber"), "episode": e.get("IndexNumber"),
                                "title": e.get("Name", "")} for e in self.get(f"/Shows/{id}/Episodes")["Items"]]
        elif i.get("MediaSources"):
            source = i["MediaSources"][0]
            defaults = {source.get("DefaultAudioStreamIndex"), source.get("DefaultSubtitleStreamIndex")}
            for t in source.get("MediaStreams", []):
                kind = {"Audio": "audio", "Subtitle": "subs"}.get(t["Type"])
                if kind:
                    out[kind].append({"id": str(t["Index"]), "label": t.get("DisplayTitle") or t.get("Language") or "Track",
                                      "default": t["Index"] in defaults})
        return out

    def poster(self, id, wide):
        return f"/Items/{id}/Images/" + ("Backdrop?maxWidth=1280&quality=80" if wide else "Primary?maxWidth=300&quality=85")

    def play(self, id, audio, sub, device):
        body = {"DeviceProfile": BROWSER, "MaxStreamingBitrate": BROWSER["MaxStreamingBitrate"], "AutoOpenLiveStream": True,
                "SubtitleStreamIndex": int(sub) if sub else -1}
        if audio:
            body["AudioStreamIndex"] = int(audio)
        info = fetch(f"{self.s['url']}/Items/{id}/PlaybackInfo", self.headers(device), method="POST", body=body, timeout=60)
        if not info.get("MediaSources"):
            raise ValueError(info.get("ErrorCode") or "The server found nothing playable")
        source, session = info["MediaSources"][0], info.get("PlaySessionId", "")
        play = {"session": session, "prefix": f"/videos/{id}/"}
        if source.get("SupportsDirectPlay"):
            query = urlencode({"static": "true", "mediaSourceId": source["Id"], "playSessionId": session})
            return {**play, "entry": f"/Videos/{id}/stream?{query}", "prefix": None, "hls": False}
        if not source.get("TranscodingUrl"):
            raise ValueError("The server can't convert this file for a browser")
        entry = source["TranscodingUrl"]
        # Jellyfin writes the id with dashes here, so the allowed folder comes from its own URL.
        return {**play, "entry": entry, "prefix": "/".join(entry.split("?")[0].split("/")[:3]).lower() + "/", "hls": True}

    def ping(self, play):
        pass  # These servers restart a conversion themselves when the player asks for the next piece.

    def stop(self, play):
        query = urlencode({"deviceId": play["device"], "playSessionId": play["session"]})
        request(f"{self.s['url']}/Videos/ActiveEncodings?{query}", self.headers(play["device"]), method="DELETE").close()

    def playing(self):
        return [{**self.card(x["NowPlayingItem"]), "user": x.get("UserName", ""), "device": x.get("Client", ""),
                 "paused": x.get("PlayState", {}).get("IsPaused", False),
                 "percent": percent(x.get("PlayState", {}).get("PositionTicks"), x["NowPlayingItem"].get("RunTimeTicks"))}
                for x in self.get("/Sessions") if x.get("NowPlayingItem")]


class Silo(EmbyFamily):
    # Silo's Jellyfin-style /Sessions only lists plays started with the same token,
    # so everyone's plays come from its native admin API.
    def playing(self):
        rows = fetch(self.s["admin_url"] + "/api/v2/admin/sessions", {"Authorization": f"Bearer {self.s['token']}"})["items"]
        return [{**card(x.get("media_item_id"), x.get("media_type"), x.get("series_title") or x.get("media_title"),
                        x.get("media_title") if x.get("series_title") else "",
                        code=episode_code(x.get("season_number"), x.get("episode_number"))),
                 "user": x.get("profile_name") or x.get("username", ""), "device": x.get("client_name", ""),
                 "paused": x.get("is_paused", False), "percent": percent(x.get("position_seconds"), x.get("file_duration"))}
                for x in rows]


def connect(s):
    return {"plex": Plex, "silo": Silo}.get(s["type"], EmbyFamily)(s)


def explain(e):
    """An error message that is safe to show: never a URL with a token in it."""
    if isinstance(e, HTTPError):
        return {401: "The server rejected the token", 403: "The token isn't allowed to do this",
                404: "Not found on the server"}.get(e.code, f"The server answered HTTP {e.code}")
    return str(e) if type(e) is ValueError else "Couldn't reach the server" if isinstance(e, OSError) else "Unexpected answer from the server"
