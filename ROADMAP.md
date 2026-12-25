# Roadmap

Goal: one place to browse, play and watch together across Plex, Jellyfin, Emby and Silo.

Order matters more than dates. Each phase is worth using on its own.

## Built, tested only on simulated servers

- [x] Sidebar, poster rows, libraries, seasons and episodes, search across servers
- [x] Plex home rows: continue watching, recently released, pinned collections
- [x] Browser playback with audio and subtitle choice
- [x] Watch-together rooms by invite link
- [x] Go backend
- [x] Accounts by invite: username or email, Google, Apple

## 1. Works on real servers

Nothing later matters until this is true.

- [ ] Build the Docker image and run it
- [ ] Plex: browse, play an MP4, play an MKV, burn in anime subtitles, resume
- [ ] Repeat for Jellyfin, Emby and Silo
- [ ] Two people in a room on different networks
- [ ] HTTPS access from outside the home
- [ ] Google and Apple sign-in with real keys
- [ ] Run the tests on GitHub for every change

Done when: a full episode plays start to finish on each server, and a friend outside the house can join.

## 2. Good for everyday watching

- [ ] Save progress and watched status back to each server
- [ ] Play the next episode automatically
- [ ] Continue watching for Jellyfin, Emby and Silo (needs a user to be chosen for each server)
- [ ] Combine the same title from several servers into one poster
- [ ] Plex watchlist in the sidebar
- [ ] Quality choice for slow connections

Done when: you can go a week without opening the Plex app.

## 3. Better watch together

- [ ] Carry the room on to the next episode
- [ ] Wait for anyone who is buffering
- [ ] Host-only controls, as an option
- [ ] Chat and reactions
- [ ] Faster pause and seek than today's one-second check

Done when: a group can watch several episodes without anyone sending a new link.

## 4. Share it with other people

- [ ] Each person's own libraries and progress, through their own Plex or Jellyfin login
- [ ] Passkeys
- [ ] Add and edit servers in the app
- [ ] Limit how many conversions run at once
- [ ] Choose a license
- [ ] Security review before anyone else hosts it

Done when: someone else can set it up from the README alone.

## Later, if wanted

- Native iPhone and Apple TV app on AetherEngine, and an Android app, so the server converts less
- Casting and other TV apps
- Fully cloud-hosted version with a small agent at home. Video would then cross the host, which costs money for
  every hour watched, so it needs a plan for who pays.

## Not planned

- Storing or downloading media
- Live TV, music and photos
