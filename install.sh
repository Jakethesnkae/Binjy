#!/usr/bin/env bash
# Starts Mizly on this server (Debian or Ubuntu) and puts it on its address with https:
#   curl -fsSL https://raw.githubusercontent.com/Mizlytv/Mizly/main/install.sh | sudo bash
# This only starts deploy/mizly-update, which checks who signed the newest version and then runs this file from it. After the first time: sudo mizly-update
# Everything Mizly keeps is in /home/Mizly. If MetaDB runs here too, its nginx and Certbot serve both.
set -euo pipefail

SITES=${MIZLY_SITE:-app.mizly.org app.metadb.net} FOLDER=/home/Mizly # one or more addresses. The first is the main one, and the others send people there
HOMEPAGE=${MIZLY_HOMEPAGE-$([ -n "${MIZLY_SITE:-}" ] || echo mizly.org)} # shows the page about Mizly
REPO=https://github.com/${MIZLY_REPO:-Mizlytv/Mizly} REF=${MIZLY_REF:-main}
WEBSITE=/home/Mizly-website # the page about Mizly, with its files in site. Its project is private, so this server needs a copy of its own
METADB=/opt/metadb/deploy
say() { printf '\n\033[1m%s\033[0m\n' "$*"; }
die() { printf '\nStopped: %s\n' "$*" >&2; exit 1; }

start_mizly() { # with extra options for docker run
  install -d -o 1000 -g 1000 $FOLDER
  if [ -e $WEBSITE/.git ]; then GIT_TERMINAL_PROMPT=0 git -C $WEBSITE pull -q --ff-only || say "The newest homepage couldn't be fetched, so $HOMEPAGE stays as it was"; fi
  if [ -d $WEBSITE/site ]; then chmod -R a+rX $WEBSITE/site; set -- -v $WEBSITE/site:/app/home:ro "$@"
  elif [ -n "$HOMEPAGE" ]; then say "$HOMEPAGE has no page yet: put it in $WEBSITE/site and run this again"; fi
  # Films and answers from strangers are read in there, so it can't take the whole machine or more rights than it has.
  run_mizly mizly "$@" && return
  docker logs --tail 15 mizly >&2 || true
  if docker image inspect mizly:before >/dev/null 2>&1 && run_mizly mizly:before "$@"; then docker tag mizly:before mizly; die "the new version didn't start, so the one from before is back on. Nothing is lost. What it said is above"; fi
  die "Mizly didn't start. See: sudo docker logs mizly"
}
run_mizly() { # an image, and options. Waits until it answers
  local image=$1; shift
  docker rm -f mizly >/dev/null 2>&1 || true
  docker run -d --name mizly --restart unless-stopped --log-driver local --cap-drop ALL --security-opt no-new-privileges --pids-limit 1000 --memory "$(awk '/^MemTotal/ {print int($2 * 3 / 4)}' /proc/meminfo)k" -p 127.0.0.1:8842:8000 -e PUBLIC_URL="https://${SITES%% *}" -e HOMEPAGE="$HOMEPAGE" -e TRUST_PROXY=1 -e VIDEO_MBPS="${MIZLY_VIDEO_MBPS:-}" -v $FOLDER:/data "$@" "$image" >/dev/null || return 1
  for _ in $(seq 30); do curl -fs localhost:8842/api/auth/options >/dev/null && return; sleep 1; done
  return 1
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
$([ $SITE != $first ] && [ $SITE != "$HOMEPAGE" ] && has_cert $first && echo "        return 302 https://$first\$request_uri;" || echo "$pass")
    }
}
EOF
}
every_site() { local n; for n in $SITES $HOMEPAGE; do site_config $n; done; }

beside_metadb() {
  cd $METADB
  exec 9>/run/lock/metadb-update.lock; flock -n 9 || { say "MetaDB is updating. Waiting until it's done, 10 minutes at most"; flock -w 600 9; } || die "MetaDB is still updating. Try again in a few minutes"
  local extra=docker-compose.override.yml compose="docker compose" inside="docker compose exec -T nginx"
  ! [ -e $extra ] || grep -q "written by Mizly's install.sh" $extra || die "$METADB/$extra already exists. Add Mizly to it by hand"
  has_cert() { $inside test -f "/etc/letsencrypt/live/$1/fullchain.pem"; }
  put() { # Written into the same file, because the container holds on to the one it was given.
    cp mizly.conf mizly.conf.old; every_site >mizly.conf.new; cat mizly.conf.new >mizly.conf; rm mizly.conf.new
    $inside nginx -t || { cat mizly.conf.old >mizly.conf; die "MetaDB's nginx didn't accept the settings, so they were taken out again"; }
    rm mizly.conf.old; $inside nginx -s reload
  }
  extras() {
    cat <<EOF
# Mizly at $SITES $HOMEPAGE, next to MetaDB. This file was written by Mizly's install.sh.
services:
  nginx:
    volumes:
      - ./mizly.conf:/etc/nginx/conf.d/mizly.conf:ro
  certbot: # gets and renews a certificate for every name in this list
    environment:
      ANALYTICS_DOMAIN: \${ANALYTICS_DOMAIN:-} $SITES $HOMEPAGE
EOF
  }

  say "Connecting $SITES $HOMEPAGE to MetaDB's nginx"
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
  for site in $SITES $HOMEPAGE; do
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
  for site in $SITES $HOMEPAGE; do
    grep -qsF "server_name $site;" /etc/nginx/conf.d/*.conf && continue
    # From the image that was just built, so there is nothing more to download.
    docker run --rm --entrypoint cat mizly nginx.conf | sed "s/app\.mizly\.org/$site/" >/tmp/mizly.conf && install -m 644 /tmp/mizly.conf "/etc/nginx/conf.d/$site.conf"
  done
  nginx -t && systemctl enable nginx && systemctl reload-or-restart nginx
  [ "${MIZLY_CERT:-1}" != 0 ] || return 0
  for site in $SITES $HOMEPAGE; do certbot --nginx --redirect -n --agree-tos --register-unsafely-without-email --keep-until-expiring -d "$site"; done
  # Certbot doesn't turn on HTTP/2, with which a browser asks for everything at once. This way of writing it works in every nginx.
  for site in $SITES $HOMEPAGE; do
    local file=/etc/nginx/conf.d/$site.conf
    grep -qE 'listen .*443 ssl( |;)' "$file" 2>/dev/null && ! grep -q http2 "$file" || continue
    cp "$file" /tmp/mizly.before && sed -i -E 's/(listen [^;#]*443 ssl)/\1 http2/' "$file"
    nginx -t 2>/dev/null || { cp /tmp/mizly.before "$file"; say "$site stays on HTTP/1.1, because this nginx doesn't take HTTP/2"; }
  done
  nginx -t && systemctl reload nginx
}

# ---------- going back to a copy
restore() { # a day like 2027-01-31, or nothing for the newest
  local copies=$FOLDER/backup day=${1:-} copy
  [ -z "$day" ] || [[ $day =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || die "write the day like 2027-01-31"
  copy=$(ls $copies/mizly-${day:-*}.db 2>/dev/null | sort | tail -1 || true)
  [ -n "$copy" ] && [ -s $copies/secret ] || die "there is no copy${day:+ of $day} in $copies. There are: $(ls $copies 2>/dev/null | grep -oE '[0-9]{4}-[0-9]{2}-[0-9]{2}' | tr '\n' ' ' || true)"
  say "Going back to $(basename "$copy" .db | cut -c7-)"
  docker stop mizly >/dev/null 2>&1 || true
  local kept=$FOLDER/before-restore # what's there now, in case the copy was the wrong one
  rm -rf $kept && install -d -m 700 -o 1000 -g 1000 $kept
  for file in mizly.db mizly.db-wal mizly.db-shm secret; do [ ! -e $FOLDER/$file ] || mv $FOLDER/$file $kept/; done
  install -o 1000 -g 1000 -m 600 "$copy" $FOLDER/mizly.db
  install -o 1000 -g 1000 -m 600 $copies/secret $FOLDER/secret
  docker start mizly >/dev/null 2>&1 || die "the copy is back, but Mizly isn't installed here. Run this again without restore"
  say "Done. What was there before is in $kept"
}

main() {
  [ "$(id -u)" = 0 ] || die "run it with sudo"
  if [ "${1:-}" = restore ]; then restore "${2:-}"; return; fi
  # Only for tests and copies of the project: MIZLY_REPO or MIZLY_REF take a version as it is, without a signature
  if [ -z "${MIZLY_SOURCE:-}${MIZLY_REPO:-}${MIZLY_REF:-}" ]; then
    local tool=/usr/local/sbin/mizly-update
    [ -x $tool ] || { curl -fsSL -o $tool.new https://raw.githubusercontent.com/Mizlytv/Mizly/main/deploy/mizly-update && chmod 755 $tool.new && mv $tool.new $tool; }
    exec $tool
  fi
  # mizly-release keeps what it writes to root, for the keys. Mizly isn't root and has to read these files.
  umask 022; [ -z "${MIZLY_SOURCE:-}" ] || chmod -R a+rX "$MIZLY_SOURCE"
  command -v docker >/dev/null || die "Docker isn't installed. Get it from https://docs.docker.com/engine/install"
  say "Building Mizly. The first time takes a few minutes"
  local commit # for the version under Settings, About; Mizly works without it
  commit=${MIZLY_COMMIT:-} # from mizly-update, which also has the source
  [ -n "${MIZLY_SOURCE:-}" ] || commit=$(curl -fsS -H "Accept: application/vnd.github.sha" "https://api.github.com/repos/${MIZLY_REPO:-Mizlytv/Mizly}/commits/$REF" || true)
  ! docker image inspect mizly >/dev/null 2>&1 || docker tag mizly mizly:before # in case the new one doesn't start
  docker build -t mizly -f deploy/Dockerfile --build-arg VERSION="$commit" "${MIZLY_SOURCE:-$REPO.git#${commit:-$REF}}"
  # mizly-release is only for the owner's server, where it was put by hand the first time
  [ -z "${MIZLY_SOURCE:-}" ] || { install -m 755 "$MIZLY_SOURCE/deploy/mizly-update" /usr/local/sbin/; [ ! -e /usr/local/sbin/mizly-release ] || install -m 755 "$MIZLY_SOURCE/deploy/mizly-release" /usr/local/sbin/; }
  if [ -e $METADB/docker-compose.yml ] && docker ps --format '{{.Names}}' | grep -qx metadb-nginx-1; then beside_metadb; start_mizly --network metadb_default
  else start_mizly; alone; fi
  docker image prune -f >/dev/null
  say "Done. Open https://${SITES%% *} now and create the owner account: whoever opens it first gets it."
}
main "$@" </dev/null
