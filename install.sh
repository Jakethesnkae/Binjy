#!/usr/bin/env bash
# Starts or updates Mizly on this server (Debian or Ubuntu) and puts it on its address with https:
#   curl -fsSL https://raw.githubusercontent.com/Jakethesnkae/Binjy/main/install.sh | sudo bash
# Everything Mizly keeps is in /home/Mizly. If MetaDB runs here too, its nginx and Certbot serve both.
set -euo pipefail

SITE=${BINJY_SITE:-app.metadb.net} FOLDER=/home/Mizly
REPO=https://github.com/${BINJY_REPO:-Jakethesnkae/Binjy} REF=${BINJY_REF:-main}
METADB=/opt/metadb/deploy
say() { printf '\n\033[1m%s\033[0m\n' "$*"; }
die() { printf '\nStopped: %s\n' "$*" >&2; exit 1; }

start_binjy() { # with extra options for docker run
  docker rm -f binjy binjy-https >/dev/null 2>&1 || true
  for old in /home/Binjy /opt/binjy; do [ -e $FOLDER ] || [ ! -e $old ] || mv $old $FOLDER; done # from when it was called Binjy
  install -d -o 1000 -g 1000 $FOLDER
  docker run -d --name binjy --restart unless-stopped -p 127.0.0.1:8842:8000 -e PUBLIC_URL="https://$SITE" -e TRUST_PROXY=1 -e VIDEO_MBPS="${BINJY_VIDEO_MBPS:-}" -v $FOLDER:/data "$@" binjy >/dev/null
  for _ in $(seq 30); do curl -fs localhost:8842/api/auth/options >/dev/null && return; sleep 1; done
  die "Mizly didn't start. See: sudo docker logs binjy"
}

# ---------- next to MetaDB
# Mizly is looked up when used, so MetaDB's nginx starts and runs whether or not Mizly does.
site_config() { # http, or https once there is a certificate
  local pass='        resolver 127.0.0.11 valid=10s ipv6=off;
        set $binjy http://binjy:8000;
        proxy_pass $binjy;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_buffering off;
        client_max_body_size 20m;
        proxy_read_timeout 120s;'
  cat <<EOF
# Mizly, written by its install.sh.
server {
    listen 80;
    listen [::]:80;
    server_name $SITE;
    access_log off;
    location /.well-known/acme-challenge/ { root /var/www/certbot; }
    location / { return $([ "$1" = https ] && echo "301 https://$SITE\$request_uri" || echo 503); }
}
EOF
  [ "$1" = https ] || return 0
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
}
EOF
}

beside_metadb() {
  cd $METADB
  exec 9>/run/lock/metadb-update.lock; flock -w 600 9 || die "MetaDB is still updating. Try again in a few minutes"
  local extra=docker-compose.override.yml compose="docker compose" inside="docker compose exec -T nginx"
  ! [ -e $extra ] || grep -Eq "written by (Mizly|Binjy)'s install.sh" $extra || die "$METADB/$extra already exists. Add Mizly to it by hand"
  has_cert() { $inside test -f "/etc/letsencrypt/live/$SITE/fullchain.pem"; }

  say "Connecting $SITE to MetaDB's nginx"
  if [ ! -e $extra ]; then
    site_config http >binjy.conf
    # Tried in the running nginx first: a mistake here would take MetaDB down as well.
    docker compose cp binjy.conf nginx:/etc/nginx/conf.d/binjy.conf >/dev/null 2>&1
    $inside nginx -t || { $inside rm -f /etc/nginx/conf.d/binjy.conf; rm binjy.conf; die "MetaDB's nginx didn't accept the settings. Nothing was changed"; }
    cat >$extra <<EOF
# Mizly at $SITE, next to MetaDB. This file was written by Mizly's install.sh.
services:
  nginx:
    volumes:
      - ./binjy.conf:/etc/nginx/conf.d/binjy.conf:ro
  certbot: # gets and renews a certificate for every name in this list
    environment:
      ANALYTICS_DOMAIN: \${ANALYTICS_DOMAIN:-} $SITE
EOF
    $compose up -d --no-deps nginx certbot || { rm -f $extra binjy.conf; $compose up -d --no-deps nginx certbot; die "MetaDB's nginx didn't come back with Mizly, so it was put back as it was"; }
  fi

  if ! has_cert; then
    say "Getting the https certificate"
    for try in 1 2 3; do
      sleep 10
      has_cert || $compose exec -T certbot certbot certonly --webroot -w /var/www/certbot -d "$SITE" --keep-until-expiring --non-interactive --agree-tos --register-unsafely-without-email || true
      has_cert && break
      [ $try = 3 ] && die "no certificate yet. Check that $SITE points at this server, then run this again in an hour. MetaDB isn't affected"
    done
  fi
  # Written into the same file, because the container holds on to the one it was given.
  site_config https >binjy.conf.new; cat binjy.conf.new >binjy.conf; rm binjy.conf.new
  $inside nginx -t || { site_config http >binjy.conf; die "MetaDB's nginx didn't accept the https settings, so they were taken out again"; }
  $inside nginx -s reload
}

# ---------- on its own
alone() {
  say "Setting up nginx"
  if [ -n "$(ss -Hltn 'sport = :80')" ] && ! systemctl -q is-active nginx; then die "something else already uses port 80, so nginx can't. Mizly itself is running on port 8842"; fi
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -q && apt-get install -y -q nginx certbot python3-certbot-nginx curl
  if [ ! -s /etc/nginx/conf.d/binjy.conf ]; then
    # From the image that was just built, so there is nothing more to download.
    docker run --rm --entrypoint cat binjy nginx.conf | sed "s/app\.metadb\.net/$SITE/" >/tmp/binjy.conf && install -m 644 /tmp/binjy.conf /etc/nginx/conf.d/binjy.conf
  fi
  nginx -t && systemctl enable nginx && systemctl reload-or-restart nginx
  [ "${BINJY_CERT:-1}" = 0 ] || certbot --nginx --redirect -n --agree-tos --register-unsafely-without-email --keep-until-expiring -d "$SITE"
}

main() {
  [ "$(id -u)" = 0 ] || die "run it with sudo"
  command -v docker >/dev/null || die "Docker isn't installed. Get it from https://docs.docker.com/engine/install"
  say "Building Mizly. The first time takes a few minutes"
  local commit # for the version under Settings, About; Mizly works without it
  commit=$(curl -fsS -H "Accept: application/vnd.github.sha" "https://api.github.com/repos/${BINJY_REPO:-Jakethesnkae/Binjy}/commits/$REF" || true)
  docker build -t binjy --build-arg VERSION="$commit" "$REPO.git#${commit:-$REF}"
  if [ -e $METADB/docker-compose.yml ] && docker ps --format '{{.Names}}' | grep -qx metadb-nginx-1; then start_binjy --network metadb_default; beside_metadb
  else start_binjy; alone; fi
  docker image prune -f >/dev/null
  say "Done. Open https://$SITE now and create the owner account: whoever opens it first gets it."
}
main "$@" </dev/null
