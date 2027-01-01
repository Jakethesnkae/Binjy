# Watch together with a room code: two people, each with a Mizly and a media server of their own, over the real relay.
# RELAY is owp-relay (go install github.com/edde746/openwatchparty/relay/cmd/owp-relay@latest). Needs ffmpeg and playwright with Chromium.
import socket,subprocess,tempfile,time,re,os,threading,sys
from playwright.sync_api import sync_playwright
import websockets.sync.client as wsc
import importlib
try: _network=importlib.import_module('playwright._impl._network')
except ImportError: _network=importlib.import_module('playwright._impl.network')
closed=_network.WebSocketRoute._channel_close_page   # it stumbles over a close without a code, and the relay then never hears of it
_network.WebSocketRoute._channel_close_page=lambda s,e:closed(s,{'code':1000,'reason':'',**e})
HERE=os.path.dirname(os.path.abspath(__file__));T=tempfile.mkdtemp();FILM=T+'/film.mp4'
subprocess.run('ffmpeg -v error -f lavfi -i testsrc=s=640x360:r=24 -f lavfi -i sine=440 -t 120 -c:v libx264 -preset ultrafast -pix_fmt yuv420p -g 24 -c:a aac -movflags +faststart'.split()+[FILM],check=True)
subprocess.run(['go','build','-o',T+'/mizly','./server'],cwd=HERE+'/..',check=True)
kill=[]
def bg(*a,**k): p=subprocess.Popen(a,**k);kill.append(p);return p
def ok(what,x,*more):
    print('ok ' if x else 'BAD',what,*more,flush=True)
    if not x: raise SystemExit(1)

def same_film():
    A.click('section .row .card >> nth=0');A.wait_for_selector('.labels')
    A.click('button:has-text("Watch together")')
    A.wait_for_selector('.gate input');A.fill('.gate input','Anna');A.click('.gate button.main')
    code=until('host gets a code',lambda:A.evaluate("document.querySelector('.lobby .code')?.innerText"))
    B.goto(BU+'/#/settings');B.wait_for_selector('text=Join with a code');B.click('text=Join with a code');B.wait_for_selector('.gate input');B.fill('.gate input >> nth=0','zzz');B.fill('.gate input >> nth=1','Ben');B.click('.gate button.main')
    until('a wrong code is explained',lambda:'6 letters' in B.inner_text('.gate .bad'))
    B.fill('.gate input >> nth=0',code.lower().replace('-',' '));B.click('.gate button.main')
    until('guest sees the room',lambda:'Starts when Anna' in B.inner_text('main'))
    until('host sees that the guest has it',lambda:'1 of 1 guest has it' in A.inner_text('main'))
    
    A.evaluate("document.querySelector('.crowd input').click()");turn(500);A.click('text=Start')
    play="video.currentTime>1&&!video.paused&&video.currentTime"
    until('both play',lambda:A.evaluate(play) and B.evaluate(play))
    def gap():
        a=A.evaluate("[performance.timeOrigin+performance.now(),video.currentTime]");b=B.evaluate("[performance.timeOrigin+performance.now(),video.currentTime]");return round((b[1]-a[1])-(b[0]-a[0])/1000,3)
    for _ in range(40):turn()
    g=[]
    for _ in range(20):turn(80);g.append(gap())
    ok('together within 0.15 s',max(map(abs,g))<.15,min(g),max(g))
    ok('guest plays from the own server',B.evaluate("watching.item.serverName")=='Ben',B.evaluate("$('how').textContent"))
    
    A.evaluate("toggle()");until('host pauses both',lambda:A.evaluate('video.paused') and B.evaluate('video.paused'))
    B.evaluate("toggle()");until('guest is told so',lambda:'Only the host' in (B.evaluate("document.querySelector('.toast')?.innerText")or''));ok('still paused',A.evaluate('video.paused'))
    A.evaluate("seekTo(60)");A.evaluate("toggle()");until('a jump takes both along',lambda:A.evaluate('video.currentTime>61&&!video.paused') and B.evaluate('video.currentTime>61&&!video.paused'))
    for _ in range(30):turn()
    ok('together after the jump',abs(gap())<.2,gap())
    B.evaluate("MENUS.audio()");B.click('dialog.pop button:has-text("French")');until('guest changes the sound by themselves',lambda:B.evaluate("watching.source.audio==='2'&&video.currentTime>62&&!video.paused") )
    until('and is back in step',lambda:abs(gap())<.2 and A.evaluate('!video.paused'),20)
    A.evaluate("$('close').onclick()");until('host takes everyone back',lambda:A.evaluate('box.hidden') and B.evaluate('box.hidden'))
    A.evaluate("document.querySelector('.crowd input').click()")
    A.click('.lobby .main');until('starts where they were',lambda:A.evaluate('video.currentTime>55&&!video.paused') and B.evaluate('video.currentTime>55&&!video.paused'))
    B.evaluate("toggle()");until('now the guest may pause',lambda:A.evaluate('video.paused'))
    A.evaluate("location.hash='#/'");A.wait_for_selector('.roombar');until('host looks around, room stays',lambda:A.inner_text('.roombar')=='Back to your room' and B.evaluate('!!room'))
    A.evaluate("api('/api/search?q=Lantern').then(d=>getItem(d.items[0].server,d.items[0].id)).then(s=>getItem(s.server,s.episodes[0].id)).then(i=>together(i)).catch(e=>window.oops=String(e))")
    until('host picks an episode',lambda:'Lantern Street' in A.inner_text('.lobby h1') and 'Lantern Street' in B.inner_text('.lobby h1'))
    until('guest has the episode',lambda:'1 of 1 guest has it' in A.inner_text('main'));A.click('.lobby .main')
    until('episode plays',lambda:A.evaluate(play) and B.evaluate(play));ok('right one',B.evaluate("watching.item.code")=='S1 E1',B.evaluate("watching.item.id"))
    A.evaluate("seekTo(118)");until('next episode is announced',lambda:'Up next' in A.inner_text('#people'),20)
    until('and plays for both',lambda:A.evaluate("watching?.item.code==='S1 E2'&&video.currentTime>.5") and B.evaluate("watching?.item.code==='S1 E2'&&video.currentTime>.5"),40)
    A.evaluate("$('close').onclick()");until('lobby again',lambda:A.evaluate('box.hidden') and B.evaluate('box.hidden'))
    A.evaluate("api('/api/search?q=Paper').then(d=>getItem(d.items[0].server,d.items[0].id)).then(i=>together(i))")
    until("guest hears that they don't have it",lambda:"isn't on any of your servers" in B.inner_text('main'));until('host too',lambda:"Doesn't have this title" in A.inner_text('main'));
    A.click('text=Leave');until('guest becomes the host',lambda:'Choose something' in B.inner_text('main'));ok('host is out',A.evaluate('!club&&!hosting'))
    B.click('text=Leave');until('all out',lambda:B.evaluate('!club&&!hosting'))

def first_episode():
    A.evaluate("void store.set('name','Anna');void api('/api/search?q=Lantern').then(d=>getItem(d.items[0].server,d.items[0].id)).then(s=>getItem(s.server,s.episodes[0].id)).then(i=>together(i))")
    until('a room for an episode',lambda:A.evaluate("document.querySelector('.lobby h1')?.innerText.includes('Lantern Street')"));A.click('.lobby .main');until('it plays',lambda:A.evaluate('video.currentTime>1&&!video.paused'))
    A.evaluate("seekTo(118)");until('the next one follows, also after the first pick',lambda:'Up next' in A.inner_text('#people') and 'S1 E2' in A.inner_text('#people'),20)
def longer_film():
    A.click('section .row .card >> nth=0');A.wait_for_selector('.labels');A.click('button:has-text("Watch together")');A.wait_for_selector('.gate input');A.fill('.gate input','Anna');A.click('.gate button.main')
    code=until('code',lambda:A.evaluate("document.querySelector('.lobby .code')?.innerText"))
    B.goto(BU+'/#/party/'+code.replace('-',''));B.wait_for_selector('.gate input');B.fill('.gate input >> nth=1','Ben');B.click('.gate button.main')
    until('guest hears about the other version',lambda:'30 seconds longer' in B.inner_text('main'));until('host too',lambda:'another version' in A.inner_text('main'));
    B.click('text=Use my version');until('accepted',lambda:'Starts when Anna' in B.inner_text('main'))
    A.click('text=Start');play="video.currentTime>1&&!video.paused&&video.currentTime"
    until('both play without asking again',lambda:A.evaluate(play) and B.evaluate(play))
    B.evaluate("location.reload()");B.wait_for_selector('.gate input');ok('name and code stay after a reload',B.evaluate("[...document.querySelectorAll('.gate input')].map(i=>i.value).join()")==code.replace('-','')+',Ben')
    B.click('.gate button.main');until('back in the room',lambda:'longer' in B.inner_text('main'));B.click('text=Use my version');until('and at the same place',lambda:B.evaluate(play) and abs(B.evaluate('video.currentTime')-A.evaluate('video.currentTime'))<.4)

def run(steps,ben):
    global A,B,BU,turn,until,gap
    bg(os.environ.get('RELAY','owp-relay'),'--addr','127.0.0.1:9977','--id','na','--prefixes','2345678',stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)   # as if it were the public one, so its codes lead here
    bg(sys.executable,HERE+'/den.py','9101','Anna','120','f1,f2',FILM);bg(sys.executable,HERE+'/den.py','9102','Ben',ben,'f1',FILM)
    for port in(9977,9101,9102):
        for _ in range(100):
            try:socket.create_connection(('127.0.0.1',port),1).close();break
            except OSError:time.sleep(.1)
    bridges=[];errs=[]
    def bridge(ws):   # what a page sends to openwatch.party goes to the relay here
        r=wsc.connect('ws://127.0.0.1:9977/v1/ws',compression=None);q=[]
        def pump():
            try:
                for m in r:q.append(m)
            except Exception:pass
        threading.Thread(target=pump,daemon=True).start()
        ws.on_message(lambda m:r.send(m));ws.on_close(lambda c,s:r.close());bridges.append((ws,q))
    with sync_playwright() as pw:
        b=pw.chromium.launch(channel=os.environ.get('BROWSER','chrome'),args=['--autoplay-policy=no-user-gesture-required','--mute-audio'])   # Chrome, because Chromium has no H.264
        def person(port,vp):
            m=bg(T+'/mizly',env={'PATH':'/none','HOME':T,'MIZLY_LOCAL':'1','DATA_DIR':tempfile.mkdtemp(),'MIZLY_PAGES':'http://127.0.0.1:9/none'},stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True)
            U=m.stdout.readline().split()[1];c=b.new_context(viewport=vp);c.set_default_timeout(10000);p=c.new_page();p.on('pageerror',lambda e:errs.append(str(e)[:300]))
            p.route_web_socket(re.compile(r'openwatch\.party'),bridge);p.route('https://openwatch.party/**',lambda r:r.abort())
            p.goto(U);p.click('text=Jellyfin');p.wait_for_selector('main form')
            [p.fill(f'main form input >> nth={n}',v) for n,v in enumerate([f'127.0.0.1:{port}','x','pw'])];p.click('main form button.main');p.click('text=Use the default settings');p.wait_for_selector('section .row .card');return p,U.split('/open')[0]
        def turn(ms=100):
            for ws,q in list(bridges):
                while q:
                    try:ws.send(q.pop(0))
                    except Exception:pass
            A.wait_for_timeout(ms)
        def until(what,f,s=30):
            t=time.time()
            while time.time()-t<s:
                turn(40)
                try:
                    x=f()
                    if x:ok(what,True,x if isinstance(x,str) else '');return x
                except Exception:pass
            for n,p in(('A',A),('B',B)):print(n,p.evaluate("JSON.stringify([video.currentTime,video.paused,video.readyState,box.hidden,club?.party.state.room])+' '+main.innerText"))
            ok(what,False)
        def gap():
            a,b=[p.evaluate("[performance.timeOrigin+performance.now(),video.currentTime]") for p in(A,B)];return round((b[1]-a[1])-(b[0]-a[0])/1000,3)
        A,_=person(9101,{'width':1280,'height':800});B,BU=person(9102,{'width':390,'height':844})
        steps();ok('no errors',not errs,errs)
    while kill:p=kill.pop();p.kill();p.wait()
try:
    run(same_film,'120');run(first_episode,'120');run(longer_film,'150')
finally:
    for p in kill:p.kill()
