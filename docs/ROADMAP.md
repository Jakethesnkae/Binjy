# Roadmap

Goal: one place to browse, play and watch together across Plex, Jellyfin, Emby and Silo.

Order matters more than dates. Each step is worth having on its own. Updated December 31, 2026.

## Done

- [x] Website, Windows app, Android and Android TV app, with the pages coming from the server
- [x] Accounts, invites, Google sign-in, an admin page, one-line install and update
- [x] Home, search and libraries joined across servers: one poster per title, played from the server that's highest in your own order, the next one if that fails
- [x] Your place kept on every server that has the title
- [x] Video straight from the media server, over the home network first in the apps
- [x] Windows: mpv with HDR, Dolby Vision and the original sound, close to Plex's picture
- [x] Android 0.6.0: ExoPlayer, with TrueHD, DTS and Dolby Digital decoded in the app
- [x] Skip intro and credits, next episode, chapters, styled subtitles, playback stats
- [x] Watch together: lobby, starting together, waiting for slow connections, next episode
- [x] Profiles in the apps, with PINs and Plex Home
- [x] Tests on GitHub for every change
- [x] Requests through Seerr, for what isn't on any server yet
- [x] Watch parties across different servers, straight between the apps
- [x] iPhone, Linux, Roku, LG, Samsung, Vizio and Xbox apps
- [x] Films fill the screen, and a small window keeps playing outside the app
- [x] Pictures while skipping, ratings, trailers, a calendar from Sonarr and Radarr, and kids mode
- [x] Downloads in the phone and desktop apps, to watch without internet
- [x] Playing on a TV without Mizly: Chromecast and DLNA from the apps, and AirPlay from an iPhone
- [x] Collections and playlists of the media servers, with Play all and Shuffle
- [x] "More like this" on a title's page, and what else someone in it is in
- [x] Signing in to Jellyfin with a short code (Quick Connect)
- [x] Plex with a short code, and servers at home found on the first page
- [x] A sleep timer
- [x] What you're watching on Discord, from the apps for computers
- [x] MetaDB, Trakt, Simkl and MDBList hear what's been seen, stars and the watchlist, whichever server it was on
- [x] Extras on a title's page: deleted scenes, interviews and the like
- [x] Subtitles and, in the apps, sound moved earlier or later
- [x] Subtitle size and color
- [x] A small player in a corner while browsing, on computers
- [x] A second subtitle language at the top of the picture
- [x] Night mode: loud scenes quieter, voices easier to hear
- [x] Trailers from the media server playing in the banner on Home
- [x] New episodes of a show downloaded by themselves, and removed once watched
- [x] Rooms on a Mizly server: chat, reactions, and voting on what to watch
- [x] Twenty-six themes, ten of them with colored lights, and your own with a code to share
- [x] Less blue light in the evening
- [x] Five styles, and steps after the first server to make Mizly your own
- [x] A screensaver on TVs
- [x] Menus in Spanish, French, German and Portuguese

## 1. Prove it on real devices

Most of the above has only run on made-up servers and emulators. Bugs found here come before everything below.

- [ ] Android phone and TV: a 4K HDR film with TrueHD sound
- [ ] Windows: a dark and a bright 4K film next to Plex, on a normal and an HDR screen
- [ ] Browser: Chrome, Edge, Firefox, Safari and an iPhone
- [ ] Jellyfin, Emby and Silo: browse, play, resume
- [ ] Two servers with the same titles: the second takes over when the first is off
- [ ] Two people in a room, in different homes

Done when: each of these plays a whole film without help.

## 2. H.265 and big films in the browser

- [ ] Say what would make this film direct on this very browser: Microsoft's extension, another browser, or the app
- [ ] "Open in Mizly": the same film at the same second in the Windows or Android app
- [ ] TrueHD, DTS and Dolby Digital decoded in the page, so the server doesn't have to touch the file
- [ ] MKV read by the page where the browser can't open it
- [ ] HDR colors done on the graphics card where the browser gets them wrong

The last three are a player of its own. It starts switched off, uses only the graphics card for the picture, keeps few pictures in memory, and becomes the
usual way only after it has run on several real computers. Where a browser has no H.265 decoder, the media server goes on converting.

Done when: a film with TrueHD sound plays in Chrome with "Original" in the playback stats.

## 3. The Android app's own settings

- [ ] Sound: to the receiver as it is, stereo
- [ ] Subtitles: place
- [x] The TV's refresh rate matched to the film
- [ ] mpv as a second player, for what ExoPlayer can't play

## 4. Everyday extras

- [x] Watchlist, with the one from Plex
- [x] AniList, season by season
- [ ] MyAnimeList
- [ ] Chat, reactions and voting in rooms with a code too, which openwatch.party doesn't carry
- [ ] Silo's own API instead of its Jellyfin one, once Silo reaches 1.0

## 5. Many people

- [ ] Limits on how many connections and conversions one person can start
- [ ] Try it with thousands of made-up users
- [ ] Security review, and the Google keys encrypted on the server
- [x] Choose a license
- [ ] Windows app signed, so Windows doesn't warn about it

Done when: strangers can sign up without it getting slow or anyone seeing what isn't theirs.

## Not planned

- An H.265 decoder that runs on the processor in the page: it was too heavy and is out
- Storing media on Mizly's server
- Live TV and music
