#!/bin/sh
# A stand-in for a MetaDB install: a site whose nginx has ports 80 and 443, and a Certbot that makes its own certificates.
set -eu
mkdir -p /opt/metadb/deploy && cd /opt/metadb/deploy
cat >Dockerfile <<'EOF'
FROM alpine
RUN apk add --no-cache openssl && printf '#!/bin/sh\nwhile [ "$1" != -d ]; do shift; done; d=/etc/letsencrypt/live/$2; mkdir -p $d; [ -f $d/fullchain.pem ] || openssl req -x509 -nodes -newkey rsa:2048 -days 9 -subj /CN=$2 -keyout $d/privkey.pem -out $d/fullchain.pem\n' >/usr/bin/certbot && chmod +x /usr/bin/certbot
EOF
cat >site.conf <<'EOF'
server { listen 80 default_server; server_name metadb.net; return 301 https://metadb.net$request_uri; }
server { listen 443 ssl default_server; http2 on; server_name metadb.net; ssl_certificate /etc/letsencrypt/live/metadb.net/fullchain.pem; ssl_certificate_key /etc/letsencrypt/live/metadb.net/privkey.pem; return 200 "the other site"; }
EOF
cat >docker-compose.yml <<'EOF'
name: metadb
services:
  nginx:
    image: nginx:1.30-alpine
    restart: unless-stopped
    ports: ["127.0.0.1:80:80", "127.0.0.1:443:443"]   # not every address: GitHub's machines use 443 on one of their own
    volumes: ["./site.conf:/etc/nginx/conf.d/default.conf:ro", "certs:/etc/letsencrypt:ro"]
  certbot:
    build: .
    environment: {ANALYTICS_DOMAIN: ""}
    command: ["sh", "-c", "certbot -d metadb.net; sleep 9999"]
    volumes: ["certs:/etc/letsencrypt"]
volumes: {certs: }
EOF
docker compose up -d --build certbot && sleep 4 && docker compose up -d nginx && sleep 2 && curl -fsk https://localhost/
