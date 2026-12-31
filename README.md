# Mizly

Browse, search and play Plex, Jellyfin, Emby and Silo in one place, and watch in sync with friends. Make an account at
[app.mizly.org](https://app.mizly.org) and connect your own servers.

Go serves the site, talks to your media servers and carries the video. The pages are TypeScript. Accounts are handled by
[Better Auth](https://better-auth.com), a small Node service that the Go program starts and stops itself.

## Run the site

Point `app.mizly.org` at a Debian or Ubuntu server with Docker, then run this there:

```sh
curl -fsSL https://raw.githubusercontent.com/Mizlytv/Mizly/main/install.sh | sudo bash
```

It builds Mizly, keeps everything in `/home/Mizly`, and puts nginx with https in front. On a server that runs MetaDB, it uses MetaDB's nginx
instead of a second one, and leaves MetaDB's own settings alone. Certbot accepts the terms of Let's Encrypt for you.

Open `https://app.mizly.org` right away and create the owner account: a new Mizly belongs to whoever opens it first. After an hour without an
owner it locks until `sudo docker restart mizly`.

To update, run it again. For another address, put it in front of `bash`: `sudo MIZLY_SITE=watch.example.com bash`. With several, like
`"watch.example.com old.example.com"`, the first is the main one, and the others send people there.

`mizly.org` shows the page about Mizly, from `/home/Mizly-website/site` on the server. If that folder is a git project, each update fetches its newest version. With an address of your own there is no such page, unless you put one there and give its address with `MIZLY_HOMEPAGE`.

Everything else is on the page:

- **Settings, Media servers:** Plex, Jellyfin, Emby or Silo. Plex is approved on Plex's own site. The others take a normal
  username and password, used once and not kept. For Silo, use the port it offers to Jellyfin apps (8096 by default).
- **A switch next to each server** hides it from Home, Libraries, Search and the Watchlist, and keeps the sign-in. Mizly doesn't ask a server that's off, so one that's down doesn't slow the others.
- **Settings, MetaDB:** marks what you've seen on [MetaDB](https://metadb.net), and passes on stars and the watchlist. Mizly only sends, and only after you connect it.
- **Settings, Requests:** your [Seerr](https://seerr.dev), Overseerr or Jellyseerr, with your own sign-in there. Search then also shows what isn't on your servers, to ask for it, and
  Settings shows how far your requests are. Mizly keeps that sign-in but not your password. The limits and approvals set on Seerr count here too.
- **Pictures while you skip:** pointing at the line in the player, dragging along it or using a TV's remote shows what's there. The media server makes those pictures: turn on *Video preview thumbnails* on Plex or Emby,
  or *Trickplay* on Jellyfin.
- **Ratings and trailers** on a title's page are the ones the media server knows. A trailer it has itself plays in Mizly. One that's on YouTube opens there, except on a TV.
- **Settings, Calendar:** your own Sonarr and Radarr, with their API key. The Calendar page then shows what comes out in the next four weeks. Mizly only reads it.
- **Find more online,** under Subtitles in the player: your own media server looks for subtitles and adds the one you choose. Plex does that by itself. On Jellyfin and Emby the owner sets up a
  service such as OpenSubtitles first, and allows each person to add subtitles.
- **Watchlist:** titles kept for later. On Jellyfin, Emby and Silo these are the person's favorites. Plex keeps a watchlist with the account instead of the server, so the
  Watchlist page asks people to approve Mizly once more. Mizly then keeps a sign-in to their whole Plex account, locked like the others, until they disconnect it there.
- **Admin:** how many people use Plex, Jellyfin, Emby and Silo, how busy Mizly is now and was in the last 7 days, how titles play and on which screens, how much video went through it or straight from the media servers (an estimate), how the computer is doing, and *Anyone can create an account*, which is on at first. When it's off, people need an invite.
- **Admin, People:** invites that work once for 7 days, password reset links, removing people, and who else is an admin.
- **Admin, This Mizly:** the main address, Google sign-in and email, only for the owner.

`/home/Mizly` holds the accounts, server sign-ins and the key that locks them. Back it up, and keep the backup private.

Each person also has their own theme, starting page, playback quality, languages, shortcuts and library order under Settings, saved to their account.
They can be exported to a file and imported again. Settings, About shows the version and, for the owner, whether GitHub has a newer one.

### Who sees what

Everyone can connect their own servers, which stay private to them. The owner can share a server with chosen people, or with
everyone when sign-ups are off, and those people then watch as the owner on it: same libraries, same progress. For separate progress, each person adds the
server with their own login.

Everyone else can only add servers on the public internet. When sign-ups are off, they can also add ones at an address the owner has already added.

### If you can't sign in

Check that `PUBLIC_URL` (`sudo docker inspect mizly`) is exactly the address you open. It overrides the saved main address. Forgotten owner password: use **Forgot your password?**, then find the link in `docker logs mizly` if email isn't set up.

`TRUST_PROXY=1` counts sign-in attempts per visitor, from the `X-Forwarded-For` that nginx sets. Leave it out if nothing is in front of Mizly.
`PORT` and `DATA_DIR` can also be changed.

## Where to run it

Mizly handles sign-in, browsing and rooms. Video goes straight from your media server to the viewer, or through Mizly where that can't be done:

| Who is watching | Where the video comes from |
|---|---|
| Someone who connected the media server with their own login | Straight from it, if it has a public address (`https`, when Mizly has that too) |
| The same person, but their browser can't reach the server | Through Mizly, by itself |
| Someone in a watch-together room who has their own login to that server | Straight from it too. The room only carries the remote |
| Someone a server is shared with, or someone in a room without a login of their own on that server | Through Mizly, because going straight there would hand them the owner's login |
| Any server on a private network | Through Mizly, which then runs on that network too |

So with a public Plex, Jellyfin, Emby or Silo, Mizly can run on a small host elsewhere, and friends who connect with their own logins cost it no video
traffic, in rooms too. Shared servers and people without a login on that server do. The player says "direct" next to the time when Mizly isn't in between. Text subtitles inside an MKV are read along with the film. Other text subtitles come through Mizly.

## Kids mode

In the apps, a profile can be a child's: Settings, Profiles, Kids mode. It only shows what's rated for the age you choose, and leaving it takes a PIN that a parent picks. The ratings are the ones on your
media servers, so a title without one stays hidden. Settings, requests, trailers and watch parties are gone there. Mizly itself holds all of this back, not only its pages.

It guards what's in Mizly, not the rest of the device. Someone who forgets the PIN has to install the app again.

## Playing on a TV without Mizly

The button with the TV on it, in the player of the phone and desktop apps, finds Chromecasts and TVs that take films over DLNA (most from Samsung, LG and Sony) on the same network.
The film goes on there from the same place, and *Mizly Control* pauses, skips and picks the language. The TV gets it straight from the media server; what it can't play is converted there. Two cases go
through the device with Mizly on it instead, so that has to stay on: a DLNA TV with a media server on https, and a DLNA TV with a film that has to be converted. Downloads play on a TV from their server, not from the device.

## Other languages

`server/web/lang.txt` has every text of the menus in English, Spanish, French, German and Portuguese, one line each. To correct one, change that line. To add a language, add a column, and its name to `TONGUES` in `ui/words.ts`.
A text that isn't there stays in English. New themes go into `ui/themes.ts`: a name, a dark background and a color.

## Downloads

The apps for phones and computers can keep movies, episodes and whole seasons on the device: **Download** on a title's page, and Settings, Downloads for what's there. They play without internet, show up on Home as
*On this device*, and the media server hears where someone stopped once it can be reached again. While a download is there, Mizly plays that instead of asking the server.

- **Original** is the file as it is, with all its languages and subtitles. It goes on where it was after a lost connection.
- **1080p, 720p and 480p** are converted by the media server, with one language and its subtitles in the picture. Plex only gives the original, because smaller ones are part of its Plex Pass.
- Whoever runs a server decides whether people may download from it. Mizly asks for that permission and follows it.
- Each profile has its own, and they go away with it. TVs, the website and Mizly on a server of your own have none.

## The Android app

The [app for phones and TVs](https://github.com/Mizlytv/Mizly-android) plays originals with Google's ExoPlayer, on the device's own video chip. What that can't play, such as DTS sound on most
phones, the page plays as in a browser.

## Finding servers at home

The Windows and Android apps look for Emby, Jellyfin and Silo on the same network when you add a server. A browser can't look around on a network, so there you type the address.

## Playing from home

When you're home, films come straight from the server on your own network and don't leave the house. If it doesn't answer there, Mizly uses its outside address.

- The Windows and Android apps find the server by themselves. This works for Plex, Jellyfin, Emby and Silo.
- In Chrome and Edge, add the server with its home address, like `192.168.1.20:8096`, and choose *Allow* when the browser asks to look on your network. This works for Jellyfin, Emby and Silo.
- Safari doesn't allow this, and Firefox may not either.
- A browser never asks for this by itself. To play Plex over your home network in a browser, turn on *Use my home network* under Settings, Video playback. Tick that the browser should remember it.
  Until then, films come over the server's internet address.
- Plex works from home in any browser that can open its `plex.direct` address. Mizly keeps that address when you sign in with Plex, so servers added before December 27, 2026 have to be added once more.

Plex shows whoever plays it as local or remote by who talks to it. So the playing device asks Plex for the film and reports progress itself, for someone's own server that it can reach. Otherwise Mizly does,
and Plex shows Mizly's address.

A server without an outside address works too. Mizly then reaches it by way of one of your own screens in that home: the app, or Mizly in Chrome or Edge. While one is open there, the server also
works in every other browser and away from home. Films then go through Mizly, so they need its bandwidth and your home's upload.

A home address is only used after a server with the right id has answered there. In Docker, the apps can only find a server by themselves if its search port is open too: `7359/udp` for Emby and
Jellyfin, `32414/udp` for Plex, or host networking. This needs https, which `install.sh` sets up.

## The Windows app

The [desktop app](https://github.com/Mizlytv/mizly-desktop) plays films on Windows with [mpv](https://mpv.io) instead of the browser: the file goes to it untouched, with
4K HEVC, HDR, Dolby Vision (sent as HDR10) and every soundtrack and subtitle in it. Its
picture, sound and subtitle settings are under *Settings, Video playback*, and stay on that computer. The app updates itself; *Settings* shows its version and a button to do it right away.

## Without a server

The coming apps carry Mizly inside them, so they work without app.mizly.org. With `MIZLY_LOCAL=1` this program runs for one person on their own
device: no accounts, only reachable from that device, and only by the app that started it. It prints the address to open, and stops when the app does.
What it keeps, such as sign-ins to media servers, is locked with the key in `MIZLY_KEY`.

Every push also makes the pages for the apps ([Releases, "For the apps"](https://github.com/Mizlytv/Mizly/releases/tag/apps)). GitHub signs them with the secret `UPDATE_KEY`,
and the apps check that with `updateKey` in `server/pages.go`. app.mizly.org keeps a copy at `/apps/pages.bin`. An app asks there first and then GitHub, once an hour,
and uses newer pages from its next start, or at once when somebody presses **Restart**. If they don't open twice in a row, it goes back to its own.
Raise `level` in `server/pages.go` when pages start to need something new from this program: older apps then keep the pages they have.

**Profiles:** several people can use one device. Each has their own sign-ins to the media servers, so their own Continue Watching, and their own settings. With more than one, or with a
PIN, the program answers nobody until the page says who is watching. People from a Plex Home can be added with their PIN from Plex. A forgotten PIN can only be solved by removing that
profile from the device, which loses nothing that's on a server. A PIN keeps others in the house out of a profile. It doesn't protect against someone who can read the device's files.

## Your other screens

Open Mizly on another screen with the same account, and **Devices** appears in the player. It starts what you're watching there at the same
spot: TVs and computers start by themselves, phones and tablets ask first. Several screens can play at once, saved as a group if you like, and play,
pause and skipping reach all of them. While something plays elsewhere, a bar at the bottom opens **Mizly Control**, a remote with position,
volume, speed, quality, audio and subtitles. A screen has to have Mizly open to be listed. Its name is under Settings, General.

## Home page

A title that several of your servers have shows up once. Mizly knows it by its TMDB, IMDb or TVDB number, or by name and year if there is none. It plays from
the server that's highest under Settings, Media servers. If that one doesn't work, the next one takes over, and your place is kept the same on all of them.
A show also lists the episodes that only another server has. Under Libraries, the ones with the same name on several
servers are one, sorted together. Any other name, like Anime, keeps its own tab.

Plex servers show the same rows as Plex's own home page, including collections you pinned there. Jellyfin, Emby and Silo show
continue watching and recently added for each library.

## Playback

Mizly asks each browser what it can play, then picks the quickest way that works:

1. **Original:** the file is sent as it is. This includes MKV in browsers that open it, such as current Chrome.
2. **Copied:** the server copies the video and only repackages it, or changes the sound.
3. **Converted:** the server re-encodes the video. This is the slow one, and only a last resort.

The player shows which one it used and how long it took to start, next to the time. If a quick way fails on some device,
the player switches to a converted version by itself.

Text subtitles (SRT, ASS, WebVTT) are drawn by the browser over the video, with the styling, positions and fonts from the file, so they don't
force a conversion. For a Plex file with built-in subtitles, Mizly reads through the file once to collect them. That is quick
when it runs on the same network as Plex, and lines appear as they are found. Picture subtitles (PGS, VobSub) still have to be converted into the video,
as do all subtitles on iPhones.

Under Settings, a quality below Original limits the data used, which usually means converting. On Plex, choosing another
soundtrack, or subtitles that get converted, also changes the remembered choice on that Plex account. Titles resume where the server
left off, but watching here doesn't yet update your place on the server.

## On Android and Android TV

The app is in [Mizly for Android](https://github.com/Mizlytv/Mizly-android). It shows these same pages full screen, and on a TV the arrows of the
remote move around in them (`ui/remote.ts`).

## Watching

- **Your place is kept on the media server**, so Continue Watching there and in its other apps goes on from where you stopped. Only for people who
  connected with their own login: what a guest watches never changes the owner's list.
- **As little converting as possible:** what the browser can play comes as the original file. Otherwise the media server repackages it, with the picture
  untouched if the browser knows it, and converts only the sound. Pictures a device can't show and picture-based subtitles are converted.
- **More for a title:** hold its poster, right-click it, or press the dots on it, and on a TV hold OK. From there you can play it, restart it, go to its show or season, take it out of Continue Watching, mark it as watched or unwatched, rate it (Plex) and see what its file is. A title that is on several servers is marked on all of them.
- **Next episode:** starts by itself after 10 seconds, unless you press **Stay here**.
- **Skipping:** tap twice on the left or right side, or use the arrow keys.
  **Skip intro** and **Skip credits** show by themselves for 10 seconds when the media server knows where those are, and with the controls after that.
- **Your own keys:** Settings, Player controls. The performance overlay (`i`) shows frames, what's loaded and where the video comes from.

## Watch together

Open a title, press **Watch together**, then **Invite**. Everyone in it needs an account on this Mizly: who opens the link without one signs in or makes an account first. They only see what the room is watching, also when they don't have that server.

- **Lobby:** everyone gathers and says when they're ready. The host starts, or picks something else without needing a new link.
- **Same moment:** the video starts once everyone has it loaded, and skipping waits for everyone again. If someone's connection runs dry, the room pauses
  for them, for at most 10 seconds, and not again within 30.
- **The remote:** everyone can play, pause and skip, unless the host turns that off.
- **Next episode:** when an episode ends, the next one starts by itself after 10 seconds, as long as the host is there. The host can press **Stay here**.

Rooms end 12 hours after the last person leaves, or when Mizly restarts.

**With a room code:** the apps that need no account have no Mizly server to hold a room, so there **Watch together** makes one with a code, such as K7M-Q2X, and a link that
opens the app in it: `mizly.org/join#K7M-Q2X`. The code can also be typed under *Settings, Join with a code*. On a Mizly with accounts, **Use a room code** in the lobby does the same, and it happens by itself when Mizly can't make a room. Everyone plays the title from their own
server, so everyone needs to have it. These rooms run on [Open Watch Party](https://openwatch.party), which other apps such as Plezy use too. Its relay sees the names, the title and where everyone is in it, and never
a media server or a sign-in.

## Security

- Use HTTPS for anything beyond your home network. Sign-in and video are readable on plain HTTP.
- Server sign-ins, the Google secret and the mail password are encrypted in the database. The key sits next to it in `/data`, so
  whoever controls this machine can still read them.
- For video that comes straight from a media server, a person's own login to that server is sent to their own browser, as those servers' own websites do.
  Nobody else's ever is.
- While anyone can create an account, strangers' video can pass through this server too, for media servers their browser can't reach directly.
- At most 500 Mbps of video goes through this server at once. Above 60% of that, new viewers get 720p, and when it's full nobody new can start; whoever is watching stays in. Films that play straight from a media server don't count. To change it, run `install.sh` with `MIZLY_VIDEO_MBPS` set.
- Mizly remembers who's signed in for up to 30 seconds. Signing out counts at once, but someone who changed their password elsewhere can stay in that long.
- Who made an account while anyone could stays out of what is shared with "Everyone I invite" when sign-ups close. Share with them by name instead. Accounts from before December 2026 count that way too if sign-ups were open at the update.
- One account can have 50 servers, 30 films and 10 rooms at once. Mizly itself takes at most three quarters of the computer's memory.
- The owner is the first account. They can make others admins, who can invite, remove and reset members, and open or close sign-ups. Admins can't
  change the owner or each other, share the owner's servers, or see the mail and Google settings.

## What is where

| Folder | What's in it |
|---|---|
| `server/` | The program itself, in Go. `main.go` starts it, `servers.go` talks to Plex, Jellyfin, Emby and Silo, and `hub.go` plays films |
| `server/web/` | What the browser gets: the page, its style, its languages, and what `ui/` is compiled into. The program carries it inside, so it has to be in there |
| `ui/` | The pages, in TypeScript |
| `auth/` | Accounts and signing in, with Better Auth |
| `deploy/` | The Docker image and the nginx settings |
| `test/` | Whole films and rooms, tried in a real browser. Tests of single parts are next to them in `server/` |
| `docs/` | The roadmap |

`install.sh` stays at the top, because every server gets it from there.

## Test

```sh
npm ci --prefix ui && npm run build --prefix ui   # the pages are TypeScript in ui/, compiled into server/web/
npm test --prefix ui
go test ./...
cd auth && npm ci && npm test
```

Includes [hls.js](https://github.com/video-dev/hls.js) 1.7.5, Apache-2.0 (`server/web/lib/hls.LICENSE`).
Includes the [Host Grotesk](https://github.com/Element-Type/HostGrotesk) typeface, SIL Open Font License (`server/web/font.LICENSE`).

Includes [JASSUB](https://github.com/ThaUnknown/jassub) 2.5.39, which draws subtitles with libass. It is bundled from the published npm package with
esbuild, and its parts are under several licenses, including LGPL-2.1-or-later. Its files in `server/web/lib/jassub-2.5.39` can be replaced with your own build.

## License

[MIT](LICENSE). The libraries in `server/web/lib` have their own licenses next to them.
