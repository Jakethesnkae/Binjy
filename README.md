# Watchcloud

Browse, search and play Plex, Jellyfin, Emby and Silo in one place, and watch in sync with friends.

Go serves the site, talks to your media servers and carries the video. Accounts are handled by
[Better Auth](https://better-auth.com), a small Node service that the Go program starts and stops itself.

## Set up

```sh
docker build -t watchcloud .
docker run -d --name watchcloud --restart unless-stopped -p 8000:8000 -v watchcloud:/data watchcloud
```

Open `http://YOUR-COMPUTER:8000` and create the owner account. Do this at home before making Watchcloud reachable from
outside: a new one belongs to whoever opens it first. After an hour without an owner it locks until restarted.

Everything else is on the page:

- **Settings, Media servers:** Plex, Jellyfin, Emby or Silo. Plex is approved on Plex's own site. The others take a normal
  username and password, used once and not kept. For Silo, use the port it offers to Jellyfin apps (8096 by default).
- **Settings, People:** invites that work once for 7 days, password reset links, and removing people.
- **Settings, This Watchcloud:** the main address, Google sign-in and email.

`/data` holds the accounts, server sign-ins and the key that locks them. Back it up, and keep the backup private.

Each person also has their own theme, playback quality, languages and library order under Settings, saved to their account.

### Who sees what

Everyone can connect their own servers, which stay private to them. The owner can share a server with everyone or with chosen
people, and those people then watch as the owner on it: same libraries, same progress. For separate progress, each person adds the
server with their own login.

Invited people can only add servers on the public internet, or ones at an address the owner has already added.

### If you can't sign in

Set the environment variable `PUBLIC_URL` to the address you open, such as `http://192.168.1.20:8000`, and restart. It overrides the saved
main address. Forgotten owner password: use **Forgot your password?**, then find the link in `docker logs watchcloud` if email isn't set up.

Behind a reverse proxy that sets `X-Forwarded-For`, set `TRUST_PROXY=1` so sign-in limits count each visitor separately, and pass on
the original `Host` header. `PORT` and `DATA_DIR` can also be changed.

## Where to run it

All video passes through Watchcloud, so your server tokens never reach a browser. Run it on the same
network as your media servers. In a cloud host, every stream would leave your home, reach the host and leave
again, and you would pay for that traffic. To reach it from outside, put an HTTPS reverse proxy or a private
network such as Tailscale in front.

## Home page

Plex servers show the same rows as Plex's own home page, including collections you pinned there. Jellyfin, Emby and Silo show
continue watching and recently added for each library.

## Playback

H.264/AAC MP4 files play as they are. Everything else (MKV, HEVC, 10-bit anime, chosen subtitles) is converted by the
media server, up to 1080p and 12 Mbps. Each person watching gets their own conversion, so three people need three.
On Plex, choosing an audio or subtitle track also changes the remembered choice on the token owner's account.

Titles resume where the server left off, but watching here doesn't yet update your place on the server.

## Watch together

Open a title, press **Watch together**, then **Invite**. Anyone with the link can watch that one title and
play, pause or seek for everyone. They can't browse. Rooms end after 12 idle hours or a restart.

## Security

- Use HTTPS for anything beyond your home network. Sign-in and video are readable on plain HTTP.
- Server sign-ins, the Google secret and the mail password are encrypted in the database. The key sits next to it in `/data`, so
  whoever controls this machine can still read them.
- Only the owner can invite or remove people, change settings, share servers, and see who is watching.

## Test

```sh
go test ./...
cd auth && npm ci && npm test
```

Includes [hls.js](https://github.com/video-dev/hls.js) 1.7.5, Apache-2.0 (`web/hls.LICENSE`).
Includes the [Host Grotesk](https://github.com/Element-Type/HostGrotesk) typeface, SIL Open Font License (`web/font.LICENSE`).
