# Working on Mizly

Go serves the site, talks to your media servers and carries the video. The pages are TypeScript. Accounts are handled by
[Better Auth](https://better-auth.com), a small Node service that the Go program starts and stops itself.

## What is where

| Folder | What's in it |
|---|---|
| `server/` | The program itself, in Go. `main.go` starts it, `servers.go` talks to Plex, Jellyfin, Emby and Silo, and `hub.go` plays films |
| `server/web/` | What the browser gets: the page, its style, its languages, and what `ui/` is compiled into. The program carries it inside, so it has to be in there |
| `ui/` | The pages, in TypeScript |
| `auth/` | Accounts and signing in, with Better Auth |
| `deploy/` | The Docker image and the nginx settings |
| `test/` | Whole films and rooms, tried in a real browser. Tests of single parts are next to them in `server/` |
| `docs/` | These pages |

`install.sh` stays at the top, because every server gets it from there.

## Test

```sh
npm ci --prefix ui && npm run build --prefix ui   # the pages are TypeScript in ui/, compiled into server/web/
go test ./...
cd auth && npm ci && npm test
```

## Languages and themes

`server/web/lang.txt` has every text of the menus in English, Spanish, French, German and Portuguese, one line each. To correct one, change that line. To add a language, add a column, and its name to `TONGUES` in `ui/words.ts`.
A text that isn't there stays in English. New themes go into `ui/themes.ts`: a name, a dark background and a color.

## Mizly inside the apps

The apps carry Mizly inside them, so they work without app.mizly.org. With `MIZLY_LOCAL=1` this program runs for one person on their own
device: no accounts, only reachable from that device, and only by the app that started it. It prints the address to open, and stops when the app does.
What it keeps, such as sign-ins to media servers, is locked with the key in `MIZLY_KEY`.

Every push also makes the pages for the apps ([Releases, "For the apps"](https://github.com/Mizlytv/Mizly/releases/tag/apps)). They wait as a draft until the owner signs them (below),
and the apps check that with `updateKey` in `server/pages.go`. app.mizly.org keeps a copy at `/apps/pages-2.bin`. An app asks there first and then GitHub, once an hour,
and uses newer pages from its next start, or at once when somebody presses **Restart**. If they don't open twice in a row, it goes back to its own.
Raise `level` in `server/pages.go` when pages start to need something new from this program: older apps then keep the pages they have.

### Signing

The keys that apps and servers trust are only in `/root/mizly-keys` on the owner's server, not on GitHub. So whoever gets into the account can change the code,
but no app and no server takes it. `sudo mizly-release` there updates that server too. It shows every change since the last time, checks that GitHub built each file from exactly that commit,
asks, signs and publishes: the pages and programs for the apps, the version for servers, the Windows app and the Android apps.

`sudo mizly-release auto` lets that run by itself. Every three minutes it looks for a new version and asks with a notification on the owner's phone, through [ntfy](https://ntfy.sh). After a tap it signs,
publishes and updates that server. A tap counts for exactly one commit. `sudo mizly-release auto off` stops it. To get a version out, somebody needs the GitHub account and the phone (or what ntfy.sh passes on to it).

The first time on that server:

```
sudo curl -fsSLo /usr/local/sbin/mizly-release https://raw.githubusercontent.com/Mizlytv/Mizly/main/deploy/mizly-release
sudo chmod 755 /usr/local/sbin/mizly-release
sudo mizly-release setup
```

`new.key` was made on that server (`openssl genpkey -algorithm ed25519`) and is what current apps and servers trust. Only its public half is in this project. `update.key` is for apps from before 2027.

The setup asks for a token, and then moves the older keys over from GitHub: `.github/workflows/move-key.yml` locks it so that only this server can open it. Once it says so, make a copy
that isn't online, and delete the three secrets on GitHub.

To try a version before everyone gets it, `deploy/mizly-try` puts a second Mizly next to the real one.

What this can't stop: a yes to a bad change, so read the list; the very first install on a server, which trusts GitHub; and a first download of the Windows, Linux
or Mac app by hand, because those have no certificate that the system knows.

On a TV, the arrows of the remote move around in the pages with `ui/remote.ts`.

## Other people's work in it

Includes [hls.js](https://github.com/video-dev/hls.js) 1.7.5, Apache-2.0 (`server/web/lib/hls.LICENSE`).
Includes the [Host Grotesk](https://github.com/Element-Type/HostGrotesk) typeface, SIL Open Font License (`server/web/font.LICENSE`).

Includes [JASSUB](https://github.com/ThaUnknown/jassub) 2.5.39, which draws subtitles with libass. It is bundled from the published npm package with
esbuild, and its parts are under several licenses, including LGPL-2.1-or-later. Its files in `server/web/lib/jassub-2.5.39` can be replaced with your own build.
