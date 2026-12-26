# Roadmap

Goal: one place to browse, play and watch together across Plex, Jellyfin, Emby and Silo.

Order matters more than dates. Each phase is worth using on its own.

## Built, tested only on simulated servers

- [x] Sidebar, poster rows, libraries, seasons and episodes, search across servers
- [x] Continue watching and resume on all four servers
- [x] Plex home rows: recently released, pinned collections
- [x] Browser playback with audio and subtitle choice
- [x] Settings: theme, playback quality, languages and library order, saved per person
- [x] Fast start: original files, copied video, and subtitles drawn by the browser
- [x] Watch-together rooms by invite link
- [x] Go backend
- [x] Accounts by invite: username or email, Google
- [x] Setup, servers, sharing and settings all on the page, with sign in with Plex

## 1. Works on real servers

Nothing later matters until this is true.

- [ ] Build the Docker image and run it
- [ ] Plex: browse, play an MP4, play an MKV, show anime subtitles, resume
- [ ] Repeat for Jellyfin, Emby and Silo
- [ ] Two people in a room on different networks
- [ ] HTTPS access from outside the home
- [ ] Google sign-in with real keys
- [ ] Run the tests on GitHub for every change

Done when: a full episode plays start to finish on each server, and a friend outside the house can join.

## 2. Good for everyday watching

- [x] Save progress and watched status back to each server
- [x] Play the next episode automatically
- [ ] Combine the same title from several servers into one poster
- [ ] Plex watchlist in the sidebar
- [x] Shortcuts, performance overlay, logs, backup of settings, update check
- [ ] Profiles on one account
- [ ] Downloads in the app
- [ ] A phone as the remote for the TV

Done when: you can go a week without opening the Plex app.

## 3. Better watch together

- [x] Lobby, starting together, and waiting for anyone who is buffering
- [x] Host-only controls, as an option
- [x] Carry the room on to the next episode
- [x] Instant pause and skip
- [ ] Vote on what to watch
- [ ] Each person's own soundtrack and subtitles
- [ ] Chat and reactions

Done when: a group can watch several episodes without anyone sending a new link.

## 4. Share it with other people

- [ ] Plex Home profiles with PINs
- [ ] Passkeys
- [ ] Limit how many conversions run at once
- [ ] Choose a license
- [ ] Security review before anyone else hosts it

Done when: someone else can set it up from the README alone.

## Later, if wanted

- Trakt, MyAnimeList and Seerr
- [x] Android and Android TV app that shows the website
- Native player in the Android app, and a native iPhone and Apple TV app on AetherEngine, so the server converts less
- Casting and other TV apps
- Fully cloud-hosted version with a small agent at home. Video would then cross the host, which costs money for
  every hour watched, so it needs a plan for who pays.

## Not planned

- Storing or downloading media
- Live TV, music and photos
