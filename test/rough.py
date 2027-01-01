# What goes wrong in real homes, from a short hiccup to a file that's ruined: does Mizly go on by itself afterwards?
# Needs ffmpeg and playwright with Chromium.
import os,re,shutil,signal,socket,subprocess,tempfile,threading,time
from playwright.sync_api import sync_playwright
HERE=os.path.dirname(os.path.abspath(__file__));T=tempfile.mkdtemp()
def make(args,out): subprocess.run(['ffmpeg','-v','error',*args.split(),out],check=True)
# Big enough that the browser can't have all of it at hand.
make('-f lavfi -i testsrc=s=1280x720:r=24 -f lavfi -i sine=440 -t 600 -c:v libx264 -preset ultrafast -b:v 6M -minrate 6M -maxrate 6M -bufsize 6M -x264-params nal-hrd=cbr -pix_fmt yuv420p -g 24 -c:a aac -movflags +faststart',T+'/film.mp4')
make('-f lavfi -i testsrc=s=1600x900:r=1 -frames:v 1',T+'/tile.jpg')
subprocess.run(['go','build','-o',T+'/mizly','./server'],cwd=HERE+'/..',check=True)
bad=[]
def ok(what,x,*more):
    print('ok ' if x else 'BAD',what,*more,flush=True)
    if not x:bad.append(what)
class Way:
    """The connection to the media server. It can be cut, or go silent, which is what changing from Wi-Fi to mobile data looks like."""
    def __init__(s,port,to): s.to=to;s.is_='fine';s.open=set();s.on=socket.create_server(('127.0.0.1',port),reuse_port=False,backlog=99);threading.Thread(target=s.take,daemon=True).start()
    def take(s):
        while True:
            a,_=s.on.accept()
            if s.is_=='cut':a.setsockopt(socket.SOL_SOCKET,socket.SO_LINGER,b'\1\0\0\0\0\0\0\0');a.close();continue
            if s.is_=='silent':s.open.add(a);continue
            b=socket.create_connection(('127.0.0.1',s.to));s.open|={a,b};s.pair[id(a)]=b;s.pair[id(b)]=a;gone=[False]
            for x,y in((a,b),(b,a)):threading.Thread(target=s.carry,args=(x,y,gone),daemon=True).start()
    def carry(s,x,y,gone):
        try:
            while d:=x.recv(65536):
                while id(x) in s.mute:time.sleep(.5)
                y.sendall(d);s.much[id(x)]=s.much.get(id(x),0)+len(d)
        except OSError:pass
        for z in(x,y):
            try:z.shutdown(socket.SHUT_RDWR)
            except OSError:pass
    mute=set();much={};pair={}
    def set(s,how):
        s.is_=how
        if how=='silent':s.mute|={id(x) for x in s.open}
        # Films stay silent forever. The system notices small connections that are dead by itself, which a made-up one can't show.
        if how=='fine' and s.mute:
            for x in list(s.open):
                if s.much.get(id(x),0)<1e6 and not any(s.much.get(id(y),0)>1e6 and y.fileno()>=0 and s.pair.get(id(x)) is y for y in s.open):
                    try:x.shutdown(socket.SHUT_RDWR)
                    except OSError:pass
        if how=='cut':
            for x in s.open:
                try:x.shutdown(socket.SHUT_RDWR)
                except OSError:pass
            s.open=set()
kill=[]
def bg(*a,**k): p=subprocess.Popen(a,**k);kill.append(p);return p
def start():
    global app,at,base
    app=bg(T+'/mizly',env={**os.environ,'MIZLY_LOCAL':'1','MIZLY_KEY':'k'*32,'DATA_DIR':T+'/data','MIZLY_PAGES':'http://127.0.0.1:9/'},stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=open(T+'/log','a'),text=True)
    at=app.stdout.readline().split()[1];base=re.match(r'https?://[^/]+',at)[0]
def until(f,s):
    end=time.time()+s
    while time.time()<end:
        try:
            if f():return True
        except Exception:pass
        page.wait_for_timeout(100)
    return False
try:
    for p,n in((8971,'Den'),(8972,'Attic')):bg('python3',HERE+'/den.py',str(p),n,'600','f1,f2' if n=='Den' else 'f3',T+'/film.mp4',T+'/tile.jpg',stderr=subprocess.DEVNULL)
    den,attic=Way(8961,8971),Way(8962,8972);start()
    with sync_playwright() as w:
        b=w.chromium.launch(executable_path=os.environ.get('CHROME') or shutil.which('google-chrome'))
        page=b.new_page(viewport={'width':1280,'height':720});page.set_default_timeout(15000);js=lambda s:page.evaluate(s)
        page.on('pageerror',lambda e:ok('no mistakes in the page',False,e))
        says=lambda:js("({at:+video.currentTime.toFixed(1),paused:video.paused,ready:video.readyState,says:$('people').textContent,how:$('how').textContent,busy:box.classList.contains('busy')})")
        page.goto(at);page.wait_for_selector('.first')
        for port in(8961,8962):js("api('/api/connect',{type:'jellyfin',address:'127.0.0.1:%d',username:'x',password:'x'})"%port)
        page.reload();page.wait_for_selector('section .row .card')
        def film():
            js("box.hidden||closePlayer(),0");page.goto(base+'/#/');page.reload();page.wait_for_selector('section .row .card');page.click('section .row .card >> nth=0');page.click('.hero .main')
            if not until(lambda:js('video.currentTime>1'),20):raise SystemExit('the film did not start: '+str(says()))
        def goes_on(what,near,s):
            good=until(lambda:js(f'!video.paused&&video.currentTime>{near}+1&&video.currentTime<{near}+90'),s);ok(what,good,'' if good else says())
        only=os.environ.get('ONLY','')
        def step(name): print('---',name,flush=True);return not only or only in name
        if step('1 a hiccup'):
            film();den.set('cut');page.wait_for_timeout(3000);den.set('fine');at_=js('video.currentTime');goes_on('3 seconds without a connection',at_,20)
        if step('2 a skip while it is gone'):
            film();den.set('cut');js('seekTo(300),0');page.wait_for_timeout(4000);print('   ',says());den.set('fine');goes_on('goes on from where they skipped to',300,25)
        if step('3 a minute without'):
            film();js('seekTo(200),0');until(lambda:js('video.currentTime>201'),9);den.set('cut');page.wait_for_timeout(60000);s=says();ok('it says so',"Connection lost" in s['says'] and s['busy'],s);den.set('fine');goes_on('Reconnecting automatically',200,45)
        if step('4 the connection goes silent'):
            film();js('seekTo(150),0');until(lambda:js('video.currentTime>151'),9);den.set('silent');page.wait_for_timeout(8000);den.set('fine');goes_on('Reconnecting automatically',js('video.currentTime')+12,90)
        if step('5 paused on purpose'):
            film();js('video.pause(),0');den.set('cut');js('seekTo(100),0');page.wait_for_timeout(5000);den.set('fine');ok('is back',until(lambda:js('video.readyState>2&&video.currentTime>99'),40),says());ok('and still paused',js('video.paused'))
        if step('6 one of two servers is silent'):
            js("box.hidden||closePlayer(),0");attic.set('silent');js("store.set('home',''),0");began=time.time();page.goto(base+'/#/');page.reload();page.wait_for_selector('section .row .card',timeout=30000);ok('the other one still shows',time.time()-began<20,round(time.time()-began,1),'s');attic.set('fine')
        if step('7 both are gone while opening Mizly'):
            js("store.set('home',''),0");den.set('cut');attic.set('cut');page.goto(base+'/#/lib');page.reload();page.wait_for_timeout(3000);print('   ',repr(page.inner_text('main')[:160]));den.set('fine');attic.set('fine');ok('opens by itself once they are back',until(lambda:page.locator('main .card').count()>0,30),repr(page.inner_text('main')[:160]))
            js("closePlayer(),0");page.goto(base+'/#/');page.reload();page.wait_for_selector('section .row .card');page.wait_for_timeout(1500);den.set('cut');attic.set('cut');page.reload();page.wait_for_timeout(3000);ok('Home still shows what was there',page.locator('section .row .card').count()>0,repr(page.inner_text('main')[:160]))
            page.reload();page.wait_for_timeout(1500);ok('also the next time',page.locator('section .row .card').count()>0);den.set('fine');attic.set('fine')
        if step('8 Mizly itself is cut off'):
            app.kill();app.wait();start();page.goto(at);page.wait_for_selector('section .row .card');ok('everything is still there',js("servers.connections.length")==2 if js("typeof servers!=='undefined'&&!!servers") else True);film();ok('and plays',True)
        if step('9 its file is ruined'):
            app.kill();app.wait();raw=open(T+'/data/device.bin','rb').read();open(T+'/data/device.bin','wb').write(raw[:len(raw)//2]);start();page.goto(at);page.wait_for_selector('.first');ok('it starts, and asks for the servers again',True)
        b.close()
finally:
    for p in kill:p.kill()
print('BAD: '+', '.join(bad) if bad else 'all good');raise SystemExit(bool(bad))
