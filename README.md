<div align="center">

<img src="server/web/icon.svg" width="72" alt="">

# Mizly

**Your Plex, Jellyfin, Emby and Silo in one place.**

On your TV, phone and computer, or in the browser. Free and open source.

[mizly.org](https://mizly.org) · [Get the apps](#get-mizly) · [Run your own server](docs/server.md) · [Roadmap](docs/ROADMAP.md)

<img src="docs/pictures/computer.webp" width="820" alt="Mizly's home page on a computer: a film in a large banner, with Continue Watching below it">

</div>

Mizly plays what you already have. It doesn't come with any films.

## What it does

- **One poster for each title.** A film that's on two of your servers shows up once. If one server is off, the other takes over.
- **The original file.** The apps play it as it is, so your server has less to do.
- **Straight from your server.** At home, films stay on your own network.
- **Watch together.** Everyone sees the same second, each from their own server if they like.
- **Goes on where you stopped,** on any screen. Skip the intro, let the next episode begin, or send the film to the TV.
- **Downloads** in the phone and computer apps, for when there's no internet.
- **Works with** Seerr for requests, Sonarr and Radarr for a calendar, and MetaDB, Trakt, Simkl and MDBList for what you've seen.

## Get Mizly

| | |
|---|---|
| **Windows, Linux** | [Download](https://github.com/Mizlytv/mizly-desktop/releases/latest) |
| **Android, Android TV, Fire TV** | [Download](https://github.com/Mizlytv/Mizly-android/releases/latest) |
| **iPhone, iPad** | [Download](https://github.com/Mizlytv/mizly-ios/releases/latest), then install it with AltStore or Sideloadly |
| **Roku** | [Download and steps](https://github.com/Mizlytv/Mizly-roku) |
| **LG, Samsung, Vizio, Xbox** | [Not in the stores yet](https://github.com/Mizlytv/Mizly-tv) |

## Run your own server

For Mizly in the browser. On a Debian or Ubuntu server with Docker:

```sh
curl -fsSL https://raw.githubusercontent.com/Mizlytv/Mizly/main/install.sh | sudo bash
```

Run it again to update. Read [Running Mizly on your own server](docs/server.md) first: it says which address to set, and why to open it right away.

## Read more

- [Watching](docs/watching.md): the home page, the player, downloads, kids mode, other screens
- [Watching together](docs/together.md)
- [What you can set up](docs/settings.md)
- [Running your own server](docs/server.md): updating, backup, sharing, security
- [Working on Mizly](docs/development.md): folders, tests, languages

## License

[MIT](LICENSE). The libraries in `server/web/lib` have their own licenses next to them.
