# Watchcloud

Browse, search and play Plex, Jellyfin, Emby and Silo in one place, and watch in sync with friends.

## Configure

Set two secrets on your host. Never commit them.

`DASH_PASSWORD`: at least 12 characters. It signs you in; friends never need it.

`SERVERS`: a JSON list. Delete the servers you don't have.

```json
[
  {"name": "Plex", "type": "plex", "url": "https://plex.example.com", "token": "X-Plex-Token"},
  {"name": "Jellyfin", "type": "jellyfin", "url": "https://jf.example.com", "token": "API key"},
  {"name": "Emby", "type": "emby", "url": "https://emby.example.com", "token": "API key"},
  {"name": "Silo", "type": "silo", "url": "https://silo-jf.example.com", "admin_url": "https://silo.example.com", "token": "sa_..."}
]
```

Silo needs two addresses: `url` is its Jellyfin-compatible port (8096 by default) and
`admin_url` is its web port (8090 by default). Its token must be an unscoped account key owned by an admin.

## Run

```sh
docker build -t watchcloud .
docker run -p 127.0.0.1:8000:8000 -e DASH_PASSWORD -e SERVERS watchcloud
```

Any host that runs a Dockerfile works. `PORT` is respected and `/healthz` is the health check.

## Where to run it

All video passes through Watchcloud, so your server tokens never reach a browser. Run it on the same
network as your media servers. In a cloud host, every stream would leave your home, reach the host and leave
again, and you would pay for that traffic. To reach it from outside, put an HTTPS reverse proxy or a private
network such as Tailscale in front, and make sure the proxy sends `X-Forwarded-Proto`.

## Home page

Plex servers show the same rows as Plex's own home page, including continue watching and collections you pinned there.
Jellyfin, Emby and Silo show recently added for each library.

## Playback

H.264/AAC MP4 files play as they are. Everything else (MKV, HEVC, 10-bit anime, chosen subtitles) is converted by the
media server, up to 1080p and 12 Mbps. Each person watching gets their own conversion, so three people need three.
On Plex, choosing an audio or subtitle track also changes the remembered choice on the token owner's account.

Plex titles resume where Plex left off, but watching here doesn't yet update your place in Plex.

## Watch together

Open a title, press **Watch together**, then **Invite**. Anyone with the link can watch that one title and
play, pause or seek for everyone. They can't browse. Rooms end after 12 idle hours or a restart.

## Security

- Serve it over HTTPS only. Sign-in and video are readable on plain HTTP.
- These are admin-level tokens. Whoever controls the host can read them.
- The host must be able to reach your servers. Use HTTPS addresses or a private network such as
  Tailscale; a plain `http://` address over the internet exposes the token.

## Test

`python3 test_app.py`

Includes [hls.js](https://github.com/video-dev/hls.js) 1.7.5, Apache-2.0 (`hls.LICENSE`).
Includes the [Sofia Sans](https://github.com/lettersoup/Sofia-Sans) typeface, SIL Open Font License (`font.LICENSE`).
