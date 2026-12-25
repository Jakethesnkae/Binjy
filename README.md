# Watchcloud

Browse, search and play Plex, Jellyfin, Emby and Silo in one place, and watch in sync with friends.

Go serves the site, talks to your media servers and carries the video. Accounts are handled by
[Better Auth](https://better-auth.com), a small Node service that the Go program starts and stops itself.

## Set up

Create a `.env` file. Git ignores it; never commit it.

```
PUBLIC_URL=http://192.168.1.20:8000
SERVERS=[{"name":"Plex","type":"plex","url":"http://192.168.1.20:32400","token":"YOUR-TOKEN"}]
```

`PUBLIC_URL` must be exactly the address people type in, or signing in is refused.

```sh
docker build -t watchcloud .
docker run -p 8000:8000 --env-file .env -v watchcloud:/data watchcloud
```

The first start prints a link in the log. Open it to create the owner account. After that, joining takes an invite,
made under **Account**. Each invite works once, for 7 days.

`/data` holds the accounts and the key that signs sessions. Back it up.

### Media servers

`SERVERS` is a JSON list on one line. Each entry has `name`, `type` (`plex`, `jellyfin`, `emby` or `silo`), `url` and `token`.
Use an API key as the token for Jellyfin and Emby. Silo also needs `admin_url`: `url` is its Jellyfin-compatible
port (8096 by default), `admin_url` its web port (8090), and the token an unscoped account key owned by an admin.

### Google and Apple

Both are off until you set them up, and both need `PUBLIC_URL` to be an `https://` address with a real domain.

| Setting | Where it comes from |
|---|---|
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | Google Cloud console, OAuth client of type Web. Redirect address: `PUBLIC_URL/api/auth/callback/google` |
| `APPLE_CLIENT_ID` | Apple Developer (paid), a Services ID. Return address: `PUBLIC_URL/api/auth/callback/apple` |
| `APPLE_TEAM_ID`, `APPLE_KEY_ID`, `APPLE_PRIVATE_KEY` | Apple Developer, a Sign in with Apple key. Put the `.p8` file on one line with `\n` for line breaks |

Apple sign-in needs a restart at least every six months, because its pass is made at startup.

### Other settings

| Setting | Effect |
|---|---|
| `SMTP_URL`, `MAIL_FROM` | Sends password resets by email, such as `smtps://user:pass@smtp.example.com`. Without it, reset links are printed in the log |
| `TRUST_PROXY=1` | Set only behind a reverse proxy that sets `X-Forwarded-For`, so sign-in limits count each visitor separately |
| `PORT`, `DATA_DIR` | Default to 8000 and `data` (`/data` in Docker) |

## Where to run it

All video passes through Watchcloud, so your server tokens never reach a browser. Run it on the same
network as your media servers. In a cloud host, every stream would leave your home, reach the host and leave
again, and you would pay for that traffic. To reach it from outside, put an HTTPS reverse proxy or a private
network such as Tailscale in front.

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

- Use HTTPS for anything beyond your home network. Sign-in and video are readable on plain HTTP.
- Media server tokens are admin-level. Whoever controls this machine can read them.
- Everyone you invite can browse and play everything those tokens can see. Accounts don't separate libraries or watch history yet.
- Only the owner sees who is watching, and only the owner can invite or remove people.

## Test

```sh
go test ./...
cd auth && npm ci && npm test
```

Includes [hls.js](https://github.com/video-dev/hls.js) 1.7.5, Apache-2.0 (`web/hls.LICENSE`).
Includes the [Sofia Sans](https://github.com/lettersoup/Sofia-Sans) typeface, SIL Open Font License (`web/font.LICENSE`).
