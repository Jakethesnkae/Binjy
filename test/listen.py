# Listen along: a film plays in the app, and a phone that scanned the code plays its sound. How far apart are they?
# Needs ffmpeg and playwright with Chromium.
import os,re,shutil,signal,statistics,subprocess,tempfile,time,urllib.request
from playwright.sync_api import sync_playwright
HERE=os.path.dirname(os.path.abspath(__file__));T=tempfile.mkdtemp();P=os.environ.get('PICTURES')
def make(args): subprocess.run(['ffmpeg','-v','error',*args.split()],check=True)
# One film with two soundtracks, and the same film small and in pieces, once with each of them.
make(f'-f lavfi -i testsrc=s=640x360:r=24 -f lavfi -i sine=440 -f lavfi -i sine=880 -t 180 -map 0 -map 1 -map 2 -c:v libx264 -preset ultrafast -pix_fmt yuv420p -g 48 -c:a aac -movflags +faststart {T}/film.mp4')
for n in(1,2):
    os.makedirs(f'{T}/pieces/{n}');make(f'-i {T}/film.mp4 -map 0:v -map 0:{n} -s 160x90 -c:v libx264 -preset ultrafast -b:v 60k -g 72 -c:a aac -f hls -hls_time 3 -hls_playlist_type vod -hls_segment_filename {T}/pieces/{n}/%d.ts {T}/pieces/{n}/main.m3u8')
subprocess.run(['go','build','-o',T+'/mizly','./server'],cwd=HERE+'/..',check=True)
bad=[];runs=[]
def bg(*a,**k): x=subprocess.Popen(a,**k);runs.append(x);return x
def ok(what,x,*more):
    print('ok ' if x else 'BAD',what,*more,flush=True)
    if not x:bad.append(what)
def until(what,see,wait=12):
    end=time.time()+wait;last=None
    while time.time()<end:
        try:
            last=see()
            if last:return ok(what,True,f'{wait-(end-time.time()):.1f} s') or last
        except Exception as e:last=str(e)[:200]
        phone.wait_for_timeout(50)
    ok(what,False,last)
def answers(at):
    try:return urllib.request.urlopen(at,timeout=3).status
    except urllib.error.HTTPError as e:return e.code
    except Exception:return 0
try:
    bg('python3',HERE+'/den.py','8961','Den','180','f1,f2',T+'/film.mp4',env={**os.environ,'PIECES':T+'/pieces'})
    app=bg(T+'/mizly',env={**os.environ,'MIZLY_LOCAL':'1','DATA_DIR':T+'/data','MIZLY_PAGES':'http://127.0.0.1:9/'},stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True)
    at=app.stdout.readline().split()[1]
    with sync_playwright() as w:
        # Two browsers, so neither slows the other's clock
        start=lambda:w.chromium.launch(executable_path=os.environ.get('CHROME') or shutil.which('google-chrome'),args=['--autoplay-policy=user-gesture-required'])
        tv=start().new_context(viewport={'width':1280,'height':720}).new_page();phone=start().new_context(viewport={'width':390,'height':844},has_touch=True,is_mobile=True,locale='es-ES').new_page()
        for name,p in(('film',tv),('phone',phone)):p.set_default_timeout(12000);p.on('pageerror',lambda e,name=name:print('   PAGE ERROR',name,e))
        js,ear=tv.evaluate,phone.evaluate
        def picture(p,n):
            if P:os.makedirs(P,exist_ok=True);p.wait_for_timeout(500);p.screenshot(path=f'{P}/{n}.png')
        NOW='performance.timeOrigin+performance.now()'
        def apart(times=25):
            """How much the phone is behind, in ms: both say where they are and when that was."""
            all=[]
            for _ in range(times):
                a=js(f'[video.currentTime,{NOW},video.playbackRate]');b=ear(f'[listenTest().at,{NOW}]');all.append(((a[0]+(b[1]-a[1])/1000*a[2])-b[0])*1000);phone.wait_for_timeout(120)
            return statistics.median(all),max(map(abs,all))
        def near(ms=80):m,most=apart(6);return abs(m)<ms and most<ms*2
        tv.goto(at);tv.click('text=Jellyfin');tv.wait_for_selector('main form');[tv.fill(f'main form input >> nth={n}',v) for n,v in enumerate(['127.0.0.1:8961','x','pw'])];tv.click('main form button.main');tv.click('text=Use the default settings')
        tv.click('section .row .card >> nth=0');tv.click('.hero .main');until('the film plays',lambda:js('video.currentTime>1'))
        js('MENUS.more()');tv.click('dialog.pop button:has-text("Listen on a phone")');tv.wait_for_selector('.scanning svg.qr');url=js('ears.url');ok('a code, and the film goes on',js('!video.paused'),re.sub(r'[\d.]+:\d+/listen/.*','…',url));picture(tv,'listen-code')
        phone.goto(url);phone.wait_for_selector('text=Escuchar');ok('the phone speaks its own language',phone.locator('#listening h1').inner_text().startswith('Harbor Lights'));ok('two soundtracks to choose from',phone.locator('#listening .group button').count()==2);picture(phone,'listen-phone')
        until('the TV sees it',lambda:tv.locator('.scanning [role=status]').inner_text().startswith('1 phone'))
        phone.tap('#listening .main');until('sound',lambda:ear('!listenTest().paused&&listenTest().ready>2'));until('in step',near,20);phone.wait_for_timeout(4000);m,most=apart(40);ok('stays in step',abs(m)<40 and most<100,f'{m:.0f} ms apart, {most:.0f} at most')
        js('toggle(),0');until('pauses with the film',lambda:ear('listenTest().paused'),3);js('toggle(),0');until('goes on with it',lambda:not ear('listenTest().paused'),4);until('in step again',near,15)
        js('seekTo(100),0');until('skips with it',lambda:ear('listenTest().at>99'),6);until('in step there',near,15)
        phone.tap('#listening .group button >> nth=1');until('another language',lambda:ear("performance.getEntriesByType('resource').some(e=>e.name.includes('/ears/2/'))"));until('in step in that one',near,20)
        ear("(r=>{r.value='200';r.dispatchEvent(new Event('input'))})(document.querySelector('.timing input'))");until('later, for other earphones',lambda:150<apart(5)[0]<250,15);ear("(r=>{r.value='0';r.dispatchEvent(new Event('input'))})(document.querySelector('.timing input'))")
        # Only this film's sound, and nothing else of Mizly
        door=re.match(r'https?://[^/]+',url)[0];ok('nothing else through that door',[answers(door+p) for p in('/','/index.html','/api/home','/api/version','/listen/wrong/x/where','/play/wrong/x')]==[404]*6,[answers(door+p) for p in('/','/index.html','/api/home','/api/version','/listen/wrong/x/where','/play/wrong/x')])
        js("getItem(home.rows[0].items[0].server,'Df2').then(i=>openPlayer(titleOf(i),{server:i.server,id:i.id},20,i)),0");until('follows to the next film',lambda:'Paper Moons' in phone.locator('#listening h1').inner_text(),15);until('with its sound',lambda:ear('!listenTest().paused&&listenTest().at>20&&listenTest().at<60'),15);until('in step there too',near,20);picture(phone,'listen-on')
        js('closePlayer(),0');until('over with the film',lambda:'terminó' in phone.inner_text('#listening'),5);ok('and the door is closed',answers(url)==0)
finally:
    for x in runs:x.send_signal(signal.SIGKILL)
    shutil.rmtree(T,ignore_errors=True)
print('all good' if not bad else 'BAD: '+', '.join(bad));raise SystemExit(bool(bad))
