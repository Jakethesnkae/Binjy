# Signs with made-up keys on a made-up GitHub, and updates a made-up server from that. Nobody has to be root: id is a stand-in.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd) D=$(mktemp -d) H=http://127.0.0.1:8977 A=; mkdir -p "$D"/{bin,keys,known,hub/Mizly/{next,apps},hub/mizly-desktop/v9.8.7,hub/Mizly-android/v1.2.3}
ok() { echo "ok  $*"; }; bad() { echo "BAD $*"; cat "$D/said" 2>/dev/null; exit 1; }
printf '#!/bin/sh\necho 0\n' >"$D/bin/id"; chmod +x "$D/bin/id"; export PATH=$D/bin:$PATH
# The stand-in for GitHub's own program. It knows what was built from which commit, and hands over the Windows key the way move-key.yml does
cat >"$D/keys/gh-2.89.0" <<'S'
#!/bin/bash
case "$1 $2" in
  "workflow run") [ "$5" = Mizlytv/mizly-desktop ] || exit 1; KEY=$(cat ATHOME) CERTIFICATE=${11#certificate=}; echo "${9#id=}" >ATHOME.id; cd "$(dirname ATHOME)"; export KEY CERTIFICATE; bash -e LOCK; exit;;
  "run list") echo 7; exit;;
  "run download") mkdir -p "$9" && cp "$(dirname ATHOME)/key.cms" "$9"; exit;;
esac
[ "$1 $2" = "attestation verify" ] && [[ " $* " == *" --source-ref refs/heads/main "* ]] || exit 1
while [ $# -gt 0 ]; do [ "$1" != --source-digest ] || c=$2; [ ! -f "$1" ] || f=$1; shift; done
grep -qx "$(sha256sum "$f" | cut -d' ' -f1) $c" BUILT
S
sed -n '/      - run: |/,/^        env:/p' "$ROOT/.github/workflows/move-key.yml" | sed '1d;$d;s/^ *//' >"$D/lock"
sed -i "s#BUILT#$D/built#; s#ATHOME#$D/hub/windows.key#g; s#LOCK#$D/lock#" "$D/keys/gh-2.89.0"; chmod +x "$D/keys/gh-2.89.0"
for k in new update; do openssl genpkey -algorithm ed25519 -out "$D/keys/$k.key" 2>/dev/null; done; openssl genrsa -out "$D/keys/windows.key" 2048 2>/dev/null; echo token >"$D/keys/github-token"
openssl req -x509 -newkey rsa:2048 -nodes -subj /CN=t -days 9 -keyout "$D/a" -out "$D/b" 2>/dev/null; cat "$D/a" "$D/b" >"$D/keys/android.key"
pub() { openssl pkey -in "$D/keys/$1.key" -pubout "${@:2}"; }; sum() { sha256sum | cut -d' ' -f1; }
pub new >"$D/pub"; pub update >"$D/oldpub"; pub windows >"$D/wpub"
sed -e "s#^KEYS=[^ ]* API=[^ ]*#KEYS=$D/keys API=$H#" -e "s# WAIT=5 UPDATE=.*# WAIT=0 UPDATE=$D/after NTFY=$H UNITS=$D/units#" -e "s#\[new\]=.*#[new]=$(pub new -outform DER | sum)#" -e "s#\[update\]=.*#[update]=$(pub update -outform DER | sum)#" -e "s#\[windows\]=.*#[windows]=$(pub windows -outform DER | sum)#" -e "s#\[android\]=.*#[android]=$(openssl x509 -in "$D/b" -outform DER | sum)#" "$ROOT/deploy/mizly-release" >"$D/release"
sed -e "s#^KEY=[^ ]* KNOWN=.*#KEY=$(pub new -outform DER | base64 -w0) KNOWN=$D/known#" -e "s#^REPO=.*#REPO=$D/src FROM=file://$D/hub/Mizly/apps/signed.txt#" "$ROOT/deploy/mizly-update" >"$D/update"
grep -v '^-----' "$D/keys/update.key" >"$D/k"; mv "$D/k" "$D/keys/update.key" # the way it was pasted into GitHub: without its first and last line
mv "$D/keys/windows.key" "$D/hub/windows.key" # this one is still on GitHub
bash "$D/release" setup >"$D/said" 2>&1 && cmp -s "$D/keys/windows.key" "$D/hub/windows.key" && grep -q "All the keys are here" "$D/said" && ! grep -q "PRIVATE" "$D/hub/key.cms" && ok "a key moves over from GitHub, locked" || bad move
printf '#!/bin/sh\necho 1 >>%s\n' "$D/updates" >"$D/after"; chmod +x "$D/after"
git init -q -b main "$D/src"; git -C "$D/src" config uploadpack.allowAnySHA1InWant true; mkdir "$D/src/deploy"
printf '[ "$PWD" = "$MIZLY_SOURCE" ]; echo "$MIZLY_COMMIT $(cat what)" >>%s/installed\n' "$D" >"$D/src/install.sh"
change() { echo "$1" >"$D/src/what"; git -C "$D/src" add -A; git -C "$D/src" -c user.name=t -c user.email=t@example.com commit -qm "$1"; git -C "$D/src" rev-parse HEAD; }
built() { local f c; c=$(cat "$1.commit"); for f in "$1"/*; do echo "$(sum <"$f") $c" >>"$D/built"; done; }
build() { local n=$D/hub/Mizly/next; change "$1" >"$n.commit"; echo "pages $1" >"$n/pages.zip"; echo "program $1" >"$n/mizly-linux-x64"; (cd "$n" && sha256sum mizly-* >sums.txt); built "$n"; }
python3 - "$D" <<'P' &
import http.server,json,os,sys,urllib.parse
D=sys.argv[1]+'/hub';S='http://127.0.0.1:8977'
def release(r,t):
    f=f'{D}/{r}/{t}';c=open(f+'.commit').read().strip() if os.path.exists(f+'.commit') else 'main'
    return {'url':f'{S}/release/{r}/{t}','tag_name':t,'created_at':t,'draft':t!='apps' and not os.path.exists(f+'.out'),'target_commitish':c,'upload_url':f'{S}/up/{r}/{t}{{?name,label}}','assets':[{'name':n,'url':f'{S}/asset/{r}/{t}/{n}'} for n in sorted(os.listdir(f))]}
class H(http.server.BaseHTTPRequestHandler):
    def log_message(s,*a):pass
    def say(s,c,b):
        b=b if isinstance(b,bytes) else json.dumps(b).encode();s.send_response(c);s.send_header('Content-Length',str(len(b)));s.end_headers();s.wfile.write(b)
    def body(s):return s.rfile.read(int(s.headers['Content-Length']))
    def do_GET(s):
        if s.path.startswith('/mizly-'):
            f=D+'/'+s.path.split('/')[1]
            return s.say(200,b'{"event":"open"}\n'+(open(f,'rb').read() if os.path.exists(f) else b''))
        if s.headers.get('Authorization')!='Bearer token':return s.say(401,{})
        u=urllib.parse.urlparse(s.path);p=u.path.split('/')
        if p[1]=='asset':return s.say(200,open(D+'/'+'/'.join(p[2:]),'rb').read())
        if 'compare' in p:return s.say(200,{'status':open(D+'/status').read().strip(),'total_commits':1,'commits':[{'commit':{'message':'A change\x1b[2J\nmore','author':{'name':'Sam'},'committer':{'date':'2027-01-01T00:00:00Z'}}}]})
        r=p[3]
        s.say(200,release(r,p[-1]) if p[-2]=='tags' else [release(r,t) for t in os.listdir(f'{D}/{r}') if os.path.isdir(f'{D}/{r}/{t}')])
    def do_DELETE(s):os.remove(D+s.path.replace('/asset',''));s.say(200,{})
    def do_POST(s):
        if s.path=='/' or s.path.startswith('/mizly-'): # the notification service
            b=s.body();n=json.loads(b) if s.path=='/' else {'message':b.decode()};to=n.get('topic') or s.path[1:]
            open(D+'/'+to,'a').write(json.dumps({'event':'message',**n})+'\n');return s.say(200,{})
        u=urllib.parse.urlparse(s.path);b=s.body();n=D+u.path.replace('/up','')+'/'+urllib.parse.parse_qs(u.query)['name'][0]
        if os.path.exists(n):return s.say(422,{})
        open(n,'wb').write(b);s.say(201,{})
    def do_PATCH(s):
        assert json.loads(s.body())['draft'] is False;open(D+s.path.replace('/release','')+'.out','w').close();s.say(200,{})
http.server.ThreadingHTTPServer(('127.0.0.1',8977),H).serve_forever()
P
trap 'kill %1; rm -rf "${D:?}"' EXIT; sleep 1
release() { printf "%s\n" "$1" "$1" "$1" | setsid -w bash "$D/release" >"$D/said" 2>&1; }
update() { bash "$D/update" >"$D/said" 2>&1; }

echo ahead >"$D/hub/status"; build one
W=$D/hub/mizly-desktop/v9.8.7; printf 'a%.0s' {1..40} >"$W.commit"; echo app >"$W/Mizly-win-x64.exe"; sha=$(openssl dgst -sha512 -binary "$W/Mizly-win-x64.exe" | base64 -w0)
printf 'version: 9.8.7\nfiles:\n  - url: Mizly-win-x64.exe\n    sha512: %s\n    size: 4\npath: Mizly-win-x64.exe\nsha512: %s\n' "$sha" "$sha" >"$W/latest.yml"; built "$W"
P=$D/hub/Mizly-android/v1.2.3; printf 'b%.0s' {1..40} >"$P.commit"; python3 - "$P" <<'P'
import sys,zipfile
for n in ('Mizly-android.apk','Mizly-google-play.aab'):
    z=zipfile.ZipFile(f'{sys.argv[1]}/{n}','w');z.writestr('classes.dex',b'x'*99);z.writestr('AndroidManifest.xml',b'x');z.close()
P
# apksigner reads the lowest Android from the real manifest, and this one isn't real
printf '#!/bin/bash\nexec /usr/bin/apksigner "$1" --min-sdk-version 26 "${@:2}"\n' >"$D/bin/apksigner"; chmod +x "$D/bin/apksigner"; built "$P"
A=$D/hub/Mizly/apps
release no; [ -z "$(ls "$A")" ] && [ ! -e "$W.out" ] && [ ! -e "$P.out" ] && ok "without a yes nothing goes out" || bad no
release yes || bad "signing stopped"
for v in "pages-2.bin pub" "pages.bin oldpub"; do set -- $v; head -c 64 "$A/$1" >"$D/sig"; tail -c +65 "$A/$1" >"$D/zip"; openssl pkeyutl -verify -rawin -pubin -inkey "$D/$2" -in "$D/zip" -sigfile "$D/sig" >/dev/null && cmp -s "$D/zip" "$A/pages.zip" || bad pages; done; ok "the pages are signed the way new and old apps want it"
printf '9.8.7\nMizly-win-x64.exe %s' "$sha" >"$D/w"; sed -n 's/^signature: //p' "$W/latest.yml" | base64 -d >"$D/sig"; openssl dgst -sha256 -verify "$D/wpub" -signature "$D/sig" "$D/w" >/dev/null && [ -e "$W.out" ] && ok "so is the Windows app" || bad windows
apksigner verify --print-certs "$P/Mizly-android.apk" 2>/dev/null | grep -q "$(openssl x509 -in "$D/b" -outform DER | sum)" && jarsigner -verify "$P/Mizly-google-play.aab" 2>/dev/null | grep -q 'jar verified' && [ -e "$P.out" ] && ok "and the Android ones" || bad android
[ "$(cat "$D/updates")" = 1 ] && ok "and this server is updated after it" || bad after
update && grep -q ' one$' "$D/installed" && ok "a server takes it" || bad update
release yes; grep -q "Nothing new is waiting" "$D/said" && [ "$(cat "$D/updates")" = 1 ] && ok "nothing is signed twice" || bad twice
build two; update; ! grep -q two "$D/installed" && ok "what isn't signed yet isn't taken" || bad early
cp "$A/signed.txt" "$D/one"; sleep 1; release yes; grep -q "Sam  A change" "$D/said" && ! grep -q $'\x1b\[2J' "$D/said" && ok "the changes are shown" || bad changes
update && tail -1 "$D/installed" | grep -q ' two$' && ok "the next one too" || bad next
cp "$A/signed.txt" "$D/two"; sed -i "s/^commit .*/commit $(change evil)/" "$A/signed.txt"; ! update && grep -q "isn't signed" "$D/said" && ! grep -q evil "$D/installed" && ok "a commit that somebody put in later is refused" || bad evil
openssl genpkey -algorithm ed25519 -out "$D/other" 2>/dev/null; sed '$d' "$D/two" >"$D/t"; openssl pkeyutl -sign -rawin -inkey "$D/other" -in "$D/t" -out "$D/sig"; { cat "$D/t"; echo "signature $(base64 -w0 "$D/sig")"; } >"$A/signed.txt"; ! update && grep -q "isn't signed" "$D/said" && ok "another key is refused" || bad other
cp "$D/one" "$A/signed.txt"; ! update && grep -q older "$D/said" && ok "an older version is refused" || bad older
build three; echo changed >"$D/hub/Mizly/next/mizly-linux-x64"; ! release yes && grep -q "isn't what GitHub built" "$D/said" && ! grep -q three "$A/pages.zip" && ok "a file that somebody swapped isn't signed" || bad swapped
build four; echo behind >"$D/hub/status"; release yes; grep -q "older than what is out" "$D/said" && ! grep -q four "$A/pages.zip" && ok "an older one that waits isn't signed" || bad behind
echo ahead >"$D/hub/status"; cp "$D/keys/new.key" "$D/good"; cp "$D/other" "$D/keys/new.key"; release yes; grep -q "isn't the key" "$D/said" && ! grep -q four "$A/pages.zip" && ok "a key that no app knows isn't used" || bad key

# By itself: it asks on the phone and waits for the tap
cp "$D/good" "$D/keys/new.key"; printf '#!/bin/sh\necho "$@" >>%s\n' "$D/systemctl" >"$D/bin/systemctl"; chmod +x "$D/bin/systemctl"; mkdir "$D/units"
watch() { bash "$D/release" watch >"$D/said" 2>&1 </dev/null; }; seen() { grep -c "\"title\": \"$1" "$D/hub/$Q" || true; }
build five; watch; [ ! -e "$D/keys/phone" ] && ! grep -q five "$A/pages.zip" && ok "without a phone nothing happens by itself" || bad nophone
printf 'yes\n' | setsid -w bash "$D/release" auto >"$D/said" 2>&1; Q=$(sed -n 1p "$D/keys/phone"); Z=$(sed -n 2p "$D/keys/phone")
grep -q "$Q" "$D/said" && ! grep -q "$Z" "$D/said" && grep -q "enable --now mizly-release.timer" "$D/systemctl" && [ "$(seen "Mizly")" = 1 ] && ok "it's set up, with a test notification" || bad auto
watch; [ "$(seen "New version: Mizly")" = 1 ] && ! grep -q five "$A/pages.zip" && ok "it asks on the phone and signs nothing yet" || bad ask
watch; [ "$(seen "New version: Mizly")" = 1 ] && ! grep -q five "$A/pages.zip" && ok "it asks once" || bad asktwice
old=$(tail -1 "$D/hub/$Q" | jq -r '.actions[0].body'); curl -fsS -d "$(openssl rand -hex 16)" "$H/$Z" >/dev/null; watch; ! grep -q five "$A/pages.zip" && ok "another answer doesn't count" || bad forged
build six; curl -fsS -d "$old" "$H/$Z" >/dev/null; watch; ! grep -q six "$A/pages.zip" && [ "$(seen "New version: Mizly")" = 2 ] && ok "a tap for an older one doesn't count for a newer one" || bad stale
b=$(tail -1 "$D/hub/$Q" | jq -r '.actions[0].body'); u=$(tail -1 "$D/hub/$Q" | jq -r '.actions[0].url'); curl -fsS -d "$b" "$u" >/dev/null; n=$(wc -l <"$D/updates"); watch; grep -q six "$A/pages.zip" && [ "$(wc -l <"$D/updates")" = $((n + 1)) ] && [ "$(seen "Signed and out")" = 1 ] && ok "after the tap it's signed, out, and on this server" || bad tap
build seven; watch; b=$(tail -1 "$D/hub/$Q" | jq -r '.actions[0].body'); curl -fsS -d "$b" "$u" >/dev/null; echo changed >"$D/hub/Mizly/next/mizly-linux-x64"; ! watch && [ "$(seen "Mizly couldn")" = 0 ] && ! grep -q seven "$A/pages.zip" && ok "also after a tap, a swapped file isn't signed" || bad swapped
! watch && [ "$(seen "Mizly couldn")" = 1 ] && ok "and it says so when that stays" || bad trouble
bash "$D/release" auto off >"$D/said" 2>&1; [ ! -e "$D/keys/phone" ] && [ -z "$(ls "$D/units")" ] && ok "it can be turned off" || bad off
echo "all good"
