# What you can set up

All of it is on the page, under **Settings** and **Admin**.

- **Settings, Media servers:** Plex, Jellyfin, Emby or Silo. Plex is approved on Plex's own site. The others take a normal
  username and password, used once and not kept. For Silo, use the port it offers to Jellyfin apps (8096 by default).
- **A switch next to each server** hides it from Home, Libraries, Search and the Watchlist, and keeps the sign-in. Mizly doesn't ask a server that's off, so one that's down doesn't slow the others.
- **Settings, Services** has everything Mizly can work with. **Trackers:** [MetaDB](https://metadb.net), [Trakt](https://trakt.tv), [Simkl](https://simkl.com), [MDBList](https://mdblist.com) and [AniList](https://anilist.co) mark what you've seen, and get your stars and watchlist. Mizly only sends, and only after you connect them.
  Taking a title off the watchlist isn't passed on to Simkl, because there it would also forget that you've seen it.
  AniList gives every season of an anime a number of its own. Mizly finds the right one with the list of [anibridge-mappings](https://github.com/anibridge/anibridge-mappings) (MIT),
  which it fetches once a week for people who connected AniList. What isn't anime is left out. AniList asks people to connect an app again after a year.
- **Settings, Services, Seerr:** your [Seerr](https://seerr.dev), Overseerr or Jellyseerr, with your own sign-in there. Search then also shows what isn't on your servers, to ask for it, and
  Settings shows how far your requests are. Mizly keeps that sign-in but not your password. The limits and approvals set on Seerr count here too.
- **Settings, Video playback:** how far the skip buttons go, skipping intros and credits by itself, going back a few seconds when you resume, how soon the next episode
  starts or whether it waits for you, remembering the speed, and a sleep timer that starts by itself. None of it changes anything until you choose it.
- **Pictures while you skip:** pointing at the line in the player, dragging along it or using a TV's remote shows what's there. The media server makes those pictures: turn on *Video preview thumbnails* on Plex or Emby,
  or *Trickplay* on Jellyfin.
- **Ratings and trailers** on a title's page are the ones the media server knows. A trailer it has itself plays in Mizly. One that's on YouTube opens there, except on a TV.
- **Settings, Services, Sonarr and Radarr:** your own Sonarr and Radarr, with their API key. The Calendar page then shows what comes out in the next four weeks. Mizly only reads it.
- **Find more online,** under Subtitles in the player: your own media server looks for subtitles and adds the one you choose. Plex does that by itself. On Jellyfin and Emby the owner sets up a
  service such as OpenSubtitles first, and allows each person to add subtitles.
- **Watchlist:** titles kept for later. On Jellyfin, Emby and Silo these are the person's favorites. Plex keeps a watchlist with the account instead of the server, so the
  Watchlist page asks people to approve Mizly once more. Mizly then keeps a sign-in to their whole Plex account, locked like the others, until they disconnect it there.
- **Discord,** on the same page in the apps for computers: shows your friends there which title you're watching. Off until you turn it on, and it never tells which server a film comes from.
- **Admin:** how many people use Plex, Jellyfin, Emby and Silo, how busy Mizly is now and was in the last 7 days, how titles play and on which screens, how much video went through it or straight from the media servers (an estimate), how the computer is doing, and *Anyone can create an account*, which is on at first. When it's off, people need an invite.
- **Admin, People:** invites that work once for 7 days, password reset links, removing people, and who else is an admin.
- **Admin, This Mizly:** the main address, trackers, Google sign-in and email, only for the owner. Under trackers go the client IDs that Trakt, Simkl, MDBList, AniList and Discord give you for Mizly.
  Without them people can't connect Trakt and Simkl. The apps ask app.mizly.org for those IDs. They aren't secret.

Each person also has their own theme, starting page, playback quality, languages, shortcuts and library order under Settings, saved to their account.
They can be exported to a file and imported again. Settings, About shows the version and, for the owner, whether GitHub has a newer one.
