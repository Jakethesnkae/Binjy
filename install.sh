#!/usr/bin/env bash
# Starts or updates Mizly on this server (Debian or Ubuntu) and puts it on its address with https:
#   curl -fsSL https://raw.githubusercontent.com/Jakethesnkae/Binjy/main/install.sh | sudo bash
# Everything Mizly keeps is in /home/Mizly. If MetaDB runs here too, its nginx and Certbot serve both.
set -euo pipefail

SITES=${MIZLY_SITE:-} FOLDER=/home/Mizly # one or more addresses. The first is the main one, and browsers that open another are sent there
REPO=https://github.com/${MIZLY_REPO:-Jakethesnkae/Binjy} REF=${MIZLY_REF:-main}
METADB=/opt/metadb/deploy
say() { printf '\n\033[1m%s\033[0m\n' "$*"; }
die() { printf '\nStopped: %s\n' "$*" >&2; exit 1; }

start_mizly() { # with extra options for docker run
  docker rm -f mizly >/dev/null 2>&1 || true
  [ -e $FOLDER ] || [ ! -e /home/Binjy ] || mv /home/Binjy $FOLDER
  install -d -o 1000 -g 1000 $FOLDER
  docker run -d --name mizly --restart unless-stopped -p 127.0.0.1:8842:8000 -e PUBLIC_URL="https://${SITES%% *}" -e TRUST_PROXY=1 -e VIDEO_MBPS="${MIZLY_VIDEO_MBPS:-}" -v $FOLDER:/data "$@" mizly >/dev/null
  for _ in $(seq 30); do curl -fs localhost:8842/api/auth/options >/dev/null && return; sleep 1; done
  die "Mizly didn't start. See: sudo docker logs mizly"
}

# ---------- next to MetaDB
# Mizly is looked up when used, so MetaDB's nginx starts and runs whether or not Mizly does.
site_config() { # an address: http, or https once there is a certificate
  local SITE=$1 mode=http first=${SITES%% *} pass='        resolver 127.0.0.11 valid=10s ipv6=off;
        set $mizly http://mizly:8000;
        proxy_pass $mizly;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_buffering off;
        client_max_body_size 20m;
        proxy_read_timeout 120s;'
  ! has_cert $SITE || mode=https
  cat <<EOF
# Mizly, written by its install.sh.
server {
    listen 80;
    listen [::]:80;
    server_name $SITE;
    access_log off;
    location /.well-known/acme-challenge/ { root /var/www/certbot; }
    location / { return $([ $mode = https ] && echo "301 https://$SITE\$request_uri" || echo 503); }
}
EOF
  [ $mode = https ] || return 0
  cat <<EOF
server {
    listen 443 ssl;
    listen [::]:443 ssl;
    http2 on;
    server_name $SITE;
    ssl_certificate /etc/letsencrypt/live/$SITE/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/$SITE/privkey.pem;
    ssl_protocols TLSv1.2 TLSv1.3;
    server_tokens off;
    access_log off;
    location / {
$pass
    }
$([ $SITE = $first ] || ! has_cert $first || cat <<EOT
    location = / { # installed apps stay here, because people are signed in there
        if (\$http_user_agent !~ Binjy|Mizly) { return 302 https://$first/; }
$pass
    }
EOT
)
}
EOF
}
every_site() { local n; for n in $SITES; do site_config $n; done; }

beside_metadb() {
  cd $METADB
  exec 9>/run/lock/metadb-update.lock; flock -w 600 9 || die "MetaDB is still updating. Try again in a few minutes"
  local extra=docker-compose.override.yml compose="docker compose" inside="docker compose exec -T nginx"
  ! [ -e $extra ] || grep -Eq "written by (Mizly|Binjy)'s install.sh" $extra || die "$METADB/$extra already exists. Add Mizly to it by hand"
  if [ -e binjy.conf ]; then mv binjy.conf mizly.conf; sed -i 's/binjy/mizly/g' $extra; fi # nginx has the old file until it's started again below
  has_cert() { $inside test -f "/etc/letsencrypt/live/$1/fullchain.pem"; }
  put() { # Written into the same file, because the container holds on to the one it was given.
    cp mizly.conf mizly.conf.old; every_site >mizly.conf.new; cat mizly.conf.new >mizly.conf; rm mizly.conf.new
    $inside nginx -t || { cat mizly.conf.old >mizly.conf; die "MetaDB's nginx didn't accept the settings, so they were taken out again"; }
    rm mizly.conf.old; $inside nginx -s reload
  }
  extras() {
    cat <<EOF
# Mizly at $SITES, next to MetaDB. This file was written by Mizly's install.sh.
services:
  nginx:
    volumes:
      - ./mizly.conf:/etc/nginx/conf.d/mizly.conf:ro
  certbot: # gets and renews a certificate for every name in this list
    environment:
      ANALYTICS_DOMAIN: \${ANALYTICS_DOMAIN:-} $SITES
EOF
  }

  say "Connecting $SITES to MetaDB's nginx"
  if [ ! -e $extra ]; then
    every_site >mizly.conf
    # Tried in the running nginx first: a mistake here would take MetaDB down as well.
    docker compose cp mizly.conf nginx:/etc/nginx/conf.d/mizly.conf >/dev/null 2>&1
    $inside nginx -t || { $inside rm -f /etc/nginx/conf.d/mizly.conf; rm mizly.conf; die "MetaDB's nginx didn't accept the settings. Nothing was changed"; }
    extras >$extra
    $compose up -d --no-deps nginx certbot || { rm -f $extra mizly.conf; $compose up -d --no-deps nginx certbot; die "MetaDB's nginx didn't come back with Mizly, so it was put back as it was"; }
  elif ! extras | cmp -s - $extra; then
    put; cp $extra $extra.old; extras >$extra
    $compose up -d --no-deps nginx certbot || { mv $extra.old $extra; $compose up -d --no-deps nginx certbot; die "MetaDB's nginx didn't come back with the new settings, so it was put back as it was"; }
    rm $extra.old
  fi

  local site
  for site in $SITES; do
    has_cert $site && continue
    say "Getting the https certificate for $site"
    for try in 1 2 3; do
      sleep 10
      has_cert $site || $compose exec -T certbot certbot certonly --webroot -w /var/www/certbot -d "$site" --keep-until-expiring --non-interactive --agree-tos --register-unsafely-without-email || true
      has_cert $site && break
      [ $try = 3 ] && die "no certificate yet. Check that $site points at this server, then run this again in an hour. Everything that worked before still does"
    done
  done
  put
}

# ---------- on its own
alone() {
  say "Setting up nginx"
  if [ -n "$(ss -Hltn 'sport = :80')" ] && ! systemctl -q is-active nginx; then die "something else already uses port 80, so nginx can't. Mizly itself is running on port 8842"; fi
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -q && apt-get install -y -q nginx certbot python3-certbot-nginx curl
  local site
  for site in $SITES; do
    grep -qsF "server_name $site;" /etc/nginx/conf.d/*.conf && continue
    # From the image that was just built, so there is nothing more to download.
    docker run --rm --entrypoint cat mizly nginx.conf | sed "s/app\.metadb\.net/$site/" >/tmp/mizly.conf && install -m 644 /tmp/mizly.conf "/etc/nginx/conf.d/$site.conf"
  done
  nginx -t && systemctl enable nginx && systemctl reload-or-restart nginx
  [ "${MIZLY_CERT:-1}" != 0 ] || return 0
  for site in $SITES; do certbot --nginx --redirect -n --agree-tos --register-unsafely-without-email --keep-until-expiring -d "$site"; done
}

main() {
  [ "$(id -u)" = 0 ] || die "run it with sudo"
  command -v docker >/dev/null || die "Docker isn't installed. Get it from https://docs.docker.com/engine/install"
  at() { getent ahostsv4 "$1" | cut -d' ' -f1 | sort -u; }
  if [ -z "$SITES" ]; then
    SITES="app.mizly.org app.metadb.net" # app.metadb.net is the address from before
    [ -n "$(at app.mizly.org)" ] && [ "$(at app.mizly.org)" = "$(at app.metadb.net)" ] || { SITES=app.metadb.net; say "app.mizly.org doesn't point at this server yet, so this stays at app.metadb.net. Run it again once it does"; }
  fi
  say "Building Mizly. The first time takes a few minutes"
  local commit # for the version under Settings, About; Mizly works without it
  commit=$(curl -fsS -H "Accept: application/vnd.github.sha" "https://api.github.com/repos/${MIZLY_REPO:-Jakethesnkae/Binjy}/commits/$REF" || true)
  docker build -t mizly --build-arg VERSION="$commit" "$REPO.git#${commit:-$REF}"
  # From when it was called Binjy. It goes on running under the new name until the new one takes its place.
  docker rename binjy mizly >/dev/null 2>&1 || true
  if [ -e /etc/nginx/conf.d/binjy.conf ]; then mv /etc/nginx/conf.d/binjy.conf /etc/nginx/conf.d/mizly.conf; sed -i 's/Binjy/Mizly/' /etc/nginx/conf.d/mizly.conf; fi
  if [ -e $METADB/docker-compose.yml ] && docker ps --format '{{.Names}}' | grep -qx metadb-nginx-1; then beside_metadb; start_mizly --network metadb_default
  else start_mizly; alone; fi
  docker rmi binjy >/dev/null 2>&1 || true
  docker image prune -f >/dev/null
  say "Done. Open https://${SITES%% *} now and create the owner account: whoever opens it first gets it."
}
main "$@" </dev/null
