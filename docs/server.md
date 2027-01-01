# Running Mizly on your own server

Point `app.mizly.org` at a Debian or Ubuntu server with Docker, then run this there:

```sh
curl -fsSL https://raw.githubusercontent.com/Mizlytv/Mizly/main/install.sh | sudo bash
```

It builds Mizly, keeps everything in `/home/Mizly`, and puts nginx with https in front. On a server that runs MetaDB, it uses MetaDB's nginx
instead of a second one, and leaves MetaDB's own settings alone. Certbot accepts the terms of Let's Encrypt for you.

Open `https://app.mizly.org` right away and create the owner account: a new Mizly belongs to whoever opens it first. After an hour without an
owner it locks until `sudo docker restart mizly`.

## Updating, and other addresses

To update, run `sudo mizly-update`. It only takes a version that Mizly's owner signed on a machine of their own, so a break-in at GitHub doesn't reach your
server. If your server doesn't know that command yet, run the line above once more.

For another address, run the line above with it in front of `bash`: `sudo MIZLY_SITE=watch.example.com bash`, and in front of `mizly-update` each time after that. With several, like
`"watch.example.com old.example.com"`, the first is the main one, and the others send people there.

`mizly.org` shows the page about Mizly, from `/home/Mizly-website/site` on the server. If that folder is a git project, each update fetches its newest version. With an address of your own there is no such page, unless you put one there and give its address with `MIZLY_HOMEPAGE`.

## Backup

`/home/Mizly` holds the accounts, server sign-ins and the key that locks them. Mizly puts a copy of all of it in `/home/Mizly/backup` once a day and before
each update, and keeps the last seven. **That copy is on the same disk, so get one off the server now and then.** This makes one file to download:

```
sudo tar czf ~/mizly-backup.tgz -C /home/Mizly backup && sudo chown "$USER" ~/mizly-backup.tgz
```

Keep it private: whoever has it can use everyone's media server sign-ins.

To go back to a copy:

```
sudo mizly-update restore 2027-01-31
```

Without a day it takes the newest. What was there before goes to `/home/Mizly/before-restore`.

To move to a new server, install Mizly there, put the file in your own folder and run `sudo tar xzf ~/mizly-backup.tgz -C /home/Mizly` before that. If an update doesn't start, `install.sh` turns the version from before back on by itself.

## Who sees what

Everyone can connect their own servers, which stay private to them. The owner can share a server with chosen people, or with
everyone when sign-ups are off, and those people then watch as the owner on it: same libraries, same progress. For separate progress, each person adds the
server with their own login.

Everyone else can only add servers on the public internet. When sign-ups are off, they can also add ones at an address the owner has already added.

## If you can't sign in

Check that `PUBLIC_URL` (`sudo docker inspect mizly`) is exactly the address you open. It overrides the saved main address. Forgotten owner password: use **Forgot your password?**, then find the link in `docker logs mizly` if email isn't set up.

`TRUST_PROXY=1` counts sign-in attempts per visitor, from the `X-Forwarded-For` that nginx sets. Leave it out if nothing is in front of Mizly.
`PORT` and `DATA_DIR` can also be changed.

## Where the video goes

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
