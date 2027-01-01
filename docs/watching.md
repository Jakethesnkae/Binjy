# Watching

## The home page

A title that several of your servers have shows up once. Mizly knows it by its TMDB, IMDb or TVDB number, or by name and year if there is none. It plays from
the server that's highest under Settings, Media servers. If that one doesn't work, the next one takes over, and your place is kept the same on all of them.
A show also lists the episodes that only another server has. Under Libraries, the ones with the same name on several
servers are one, sorted together. Any other name, like Anime, keeps its own tab.

Plex servers show the same rows as Plex's own home page, including collections you pinned there. Jellyfin, Emby and Silo show
continue watching and recently added for each library.

## In the player

- **Your place is kept on the media server**, so Continue Watching there and in its other apps goes on from where you stopped. Only for people who
  connected with their own login: what a guest watches never changes the owner's list.
- **As little converting as possible:** what the browser can play comes as the original file. Otherwise the media server repackages it, with the picture
  untouched if the browser knows it, and converts only the sound. Pictures a device can't show and picture-based subtitles are converted.
- **More for a title:** hold its poster, right-click it, or press the dots on it, and on a TV hold OK. From there you can play it, restart it, go to its show or season, take it out of Continue Watching, mark it as watched or unwatched, rate it (Plex) and see what its file is. A title that is on several servers is marked on all of them.
- **Next episode:** starts by itself after 10 seconds, unless you press **Stay here**. Settings, Video playback has other times, or never.
- **Skipping:** tap twice on the left or right side, or use the arrow keys.
  **Skip intro** and **Skip credits** show by themselves for 10 seconds when the media server knows where those are, and with the controls after that.
- **Your own keys:** Settings, Player controls. The performance overlay (`i`) shows frames, what's loaded and where the video comes from.

## How a film gets to you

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
left off.

## Playing from home

The Windows and Android apps look for Emby, Jellyfin and Silo on the same network when you add a server. A browser can't look around on a network, so there you type the address.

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

## Your other screens

Open Mizly on another screen with the same account, and **Devices** appears in the player. It starts what you're watching there at the same
spot: TVs and computers start by themselves, phones and tablets ask first. Several screens can play at once, saved as a group if you like, and play,
pause and skipping reach all of them. While something plays elsewhere, a bar at the bottom opens **Mizly Control**, a remote with position,
volume, speed, quality, audio and subtitles. A screen has to have Mizly open to be listed. Its name is under Settings, General.

## On a TV without Mizly

The button with the TV on it, in the player of the phone and desktop apps, finds Chromecasts and TVs that take films over DLNA (most from Samsung, LG and Sony) on the same network.
The film goes on there from the same place, and *Mizly Control* pauses, skips and picks the language. The TV gets it straight from the media server; what it can't play is converted there. Two cases go
through the device with Mizly on it instead, so that has to stay on: a DLNA TV with a media server on https, and a DLNA TV with a film that has to be converted. Downloads play on a TV from their server, not from the device.

## Downloads

The apps for phones and computers can keep movies, episodes and whole seasons on the device: **Download** on a title's page, and Settings, Downloads for what's there. They play without internet, show up on Home as
*On this device*, and the media server hears where someone stopped once it can be reached again. While a download is there, Mizly plays that instead of asking the server.

- **Original** is the file as it is, with all its languages and subtitles. It goes on where it was after a lost connection.
- **1080p, 720p and 480p** are converted by the media server, with one language and its subtitles in the picture. Plex only gives the original, because smaller ones are part of its Plex Pass.
- Whoever runs a server decides whether people may download from it. Mizly asks for that permission and follows it.
- Each profile has its own, and they go away with it. TVs, the website and Mizly on a server of your own have none.

## Kids mode

In the apps, a profile can be a child's: Settings, Profiles, Kids mode. It only shows what's rated for the age you choose, and leaving it takes a PIN that a parent picks. The ratings are the ones on your
media servers, so a title without one stays hidden. Settings, requests, trailers and watch parties are gone there. Mizly itself holds all of this back, not only its pages.

It guards what's in Mizly, not the rest of the device. Someone who forgets the PIN has to install the app again.

## Profiles in the apps

Several people can use one device. Each has their own sign-ins to the media servers, so their own Continue Watching, and their own settings. With more than one, or with a
PIN, the program answers nobody until the page says who is watching. People from a Plex Home can be added with their PIN from Plex. A forgotten PIN can only be solved by removing that
profile from the device, which loses nothing that's on a server. A PIN keeps others in the house out of a profile. It doesn't protect against someone who can read the device's files.
