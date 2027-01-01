# What the pages do with the media server's extras: pictures while skipping, ratings, trailers, a calendar and kids mode.
# Needs ffmpeg and playwright with Chromium. PICTURES is a folder to keep screenshots in.
import json,os,re,shutil,subprocess,tempfile,time,urllib.request
from playwright.sync_api import sync_playwright
HERE=os.path.dirname(os.path.abspath(__file__));T=tempfile.mkdtemp();P=os.environ.get('PICTURES')
def make(args,out): subprocess.run(['ffmpeg','-v','error',*args.split(),out],check=True)
make('-f lavfi -i testsrc=s=640x360:r=24 -f lavfi -i sine=440 -t 120 -c:v libx264 -preset ultrafast -pix_fmt yuv420p -g 24 -c:a aac -movflags +faststart',T+'/film.mp4')
make('-f lavfi -i testsrc=s=1600x900:r=1 -frames:v 1',T+'/tile.jpg')
subprocess.run(['go','build','-o',T+'/mizly','./server'],cwd=HERE+'/..',check=True)
kill=[]
def bg(*a,**k): p=subprocess.Popen(a,**k);kill.append(p);return p
def ok(what,x,*more):
    print('ok ' if x else 'BAD',what,*more,flush=True)
    if not x: raise SystemExit(1)
def until(what,f,s=12):
    end=time.time()+s;last=None
    while time.time()<end:
        try:
            last=f()
            if last:break
        except Exception as e:last=str(e)[:200]
        page.wait_for_timeout(60)
    ok(what,last and not isinstance(last,str) or isinstance(last,str) and last.startswith('ok'),'' if last is True else last);return last
def picture(n):
    if P:os.makedirs(P,exist_ok=True);page.wait_for_timeout(700);page.screenshot(path=f'{P}/{n}.png')
try:
    den=bg('python3',HERE+'/den.py','8961','Den','120','f1,f2',T+'/film.mp4',T+'/tile.jpg')
    app=bg(T+'/mizly',env={**os.environ,'MIZLY_LOCAL':'1','DATA_DIR':T+'/data','MIZLY_PAGES':'http://127.0.0.1:9/'},stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True)
    at=app.stdout.readline().split()[1];base=re.match(r'https?://[^/]+',at)[0]
    with sync_playwright() as w:
        b=w.chromium.launch(executable_path=os.environ.get('CHROME') or shutil.which('google-chrome'))
        def fresh(**k):
            global page
            page=b.new_context(viewport={'width':1280,'height':720},**k).new_page();page.set_default_timeout(12000);page.on('pageerror',lambda e:print('   PAGE ERROR',e));page.goto(at);return page
        fresh();page.wait_for_selector('.first')
        # An app finds servers at home by itself. A browser can't, so this one pretends
        page.close();page=b.new_context(viewport={'width':412,'height':880}).new_page();page.add_init_script("window.mizlyPlayer={near:async()=>[{type:'jellyfin',address:'http://127.0.0.1:8961'},{type:'plex',address:'http://127.0.0.1:9'}],set(){},stop(){},load(){},on(){}}");page.goto(at)
        page.wait_for_selector('text=On your network');ok('servers at home on the first page','Den' in page.inner_text('.gate') and '127.0.0.1' not in page.inner_text('.gate'),page.inner_text('.gate .group'));picture('found')
        page.click('.gate .group button');page.wait_for_selector('.faces');ok('it says who watches there',page.locator('.faces button').count()==3);picture('meet')
        page.click('.faces button:has-text("Ann")');ok('and only asks for a password',page.locator('.meet input').count()==1 and 'Ann' in page.inner_text('.meet h2'));picture('meet-ann')
        page.click('text=Back to all users');page.click('.faces button:has-text("Someone else")');ok('or for a name too',page.locator('.meet input').count()==2);page.close()
        fresh();page.wait_for_selector('.first')
        js=lambda s:page.evaluate(s)
        js("api('/api/connect',{type:'jellyfin',address:'127.0.0.1:8961',username:'x',password:'x'})");page.reload()
        page.wait_for_selector('section .row .card');page.click('section .row .card >> nth=0');page.wait_for_selector('.labels')
        ok('ratings',re.sub(r'\s+',' ',page.inner_text('.scores'))=='7.9 Viewers 91% Critics',page.inner_text('.scores'));picture('title')
        # Pictures while skipping
        page.click('.hero .main');until('plays',lambda:js('video.currentTime>.5'));until('knows its pictures',lambda:js('!!strip'))
        box=page.locator('#seek').bounding_box();page.mouse.move(box['x']+box['width']/2,box['y']+box['height']/2)
        until('a picture under the pointer',lambda:js("$('peek').firstElementChild.style.backgroundImage.includes('blob:')"))
        # Near 60 of 120 s, that's picture 30: in the second image, the second row on the left
        ok('the right part of it',js("$('peek').firstElementChild.style.backgroundPosition")in('0% 25%','100% 0%'),js("$('peek').innerText+' '+$('peek').firstElementChild.style.backgroundPosition"));picture('skipping')
        size=page.locator('#peek i').bounding_box();ok('in the right shape',abs(size['width']/size['height']-16/9)<.02,size)
        page.mouse.move(600,200);ok('and gone after',js("$('peek').hidden"));js("$('close').click()")
        # Trailers
        page.click('button:has-text("Trailer")');until('the trailer plays',lambda:js("!box.hidden&&video.currentTime>.3&&play&&!watching"));ok('named',"Trailer" in page.inner_text('#what') or "Trailer" in js("$('what').textContent"))
        js('video.currentTime=119.5');until('and closes when it ends',lambda:js('box.hidden'))
        # Extras
        until('a row of extras',lambda:js("document.querySelector('[aria-label=Extras]')?.innerText.includes('Deleted scene')"));page.locator('[aria-label=Extras]').scroll_into_view_if_needed();picture('extras')
        page.click('[aria-label=Extras] .card');until('one plays',lambda:js("!box.hidden&&video.currentTime>.3&&play&&!watching"));js("$('close').click()")
        page.goto(base+'/#/');page.wait_for_selector('section .row .card');page.click('section .row .card >> nth=1');page.wait_for_selector('.labels')
        with page.context.expect_page() as other: page.click('button:has-text("Trailer")')
        ok('a trailer elsewhere opens there',True)
        # MetaDB. What it's told is tested in metadb_test.go
        page.goto(base+'/#/settings');page.route('**/api/trackers',lambda r:r.fulfill(json=[{'type':'metadb','code':True},{'type':'trakt','code':True},{'type':'mdblist','code':False}]));page.click('main a:has-text("Services")');page.wait_for_selector('main button:has-text("MetaDB")');ok('requests and the calendar are there too',page.locator('main a:has-text("Seerr")').count()==1 and page.locator('main a:has-text("Sonarr and Radarr")').count()==1);picture('services');page.click('main button:has-text("MDBList")');page.wait_for_selector('main input[type=password]');ok('MDBList asks for a key',page.locator('main a:has-text("Open MDBList")').count()==1)
        js("api=(real=>(path,...more)=>path==='/api/trackers/simkl/code'?Promise.resolve({key:'k',code:'0Q8B-3QTM',url:'https://simkl.com/pin',link:'https://simkl.com/pin?user_code=0Q8B-3QTM'}):real(path,...more))(api),joinTracker({type:'simkl',code:true}).catch(()=>{}),0");page.wait_for_selector('.qr');page.wait_for_timeout(400);picture('tracker-code')
        import cv2;page.locator('.qr').screenshot(path=T+'/qr.png');ok('a phone can read the square',cv2.QRCodeDetector().detectAndDecode(cv2.imread(T+'/qr.png'))[0]=='https://simkl.com/pin?user_code=0Q8B-3QTM');
        for who,url,link,want in (('trakt','https://auth.trakt.tv/activate','https://auth.trakt.tv/activate','https://auth.trakt.tv/activate/SZ3Z'),('simkl','https://simkl.com/pin','https://simkl.com/pin?user_code=SZ3Z','https://simkl.com/pin?user_code=SZ3Z'),('mdblist','https://mdblist.com/x','https://mdblist.com/x','https://mdblist.com/x')):
            js("api=(real=>(path,...more)=>path==='/api/trackers/%s/code'?Promise.resolve({key:'k',code:'SZ3Z',url:'%s',link:'%s'}):real(path,...more))(api),window.copied='',Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async t=>{copied=t}}}),joinTracker({type:'%s',code:true}).catch(()=>{}),0"%(who,url,link,who))
            until('the button for '+who,lambda:js("document.querySelector('.scan a.main')?.href")==want);js("document.querySelector('.scan a.main').onclick(),0");ok('copied only if it has to be',js('copied')==('SZ3Z' if who=='mdblist' else ''))
        page.click('.titlebar a');page.wait_for_selector('main button:has-text("Trakt")');ok('back from a code','uses Trakt but is not endorsed or certified by Trakt' in page.inner_text('main'));page.goto(base+'/#/')
        # Calendar
        ok('no calendar before',not page.locator('#side a:has-text("Calendar")').count())
        page.goto(base+'/#/settings/calendar');page.wait_for_selector('main .lead:has-text("Shows upcoming episodes")');page.fill('main input >> nth=0','127.0.0.1:8961');page.fill('main input >> nth=1','wrong');page.click('main form button.main')
        until('a wrong key is explained',lambda:"didn't accept" in page.inner_text('main form .bad'));page.fill('main input >> nth=1','key');page.click('main form button.main')
        page.wait_for_selector('#side a:has-text("Calendar")');page.click('#side a:has-text("Calendar")')
        until('the calendar',lambda:re.search(r'Today[\s\S]*Lantern Street\n+S1 E4, Part 4[\s\S]*Ready to watch[\s\S]*Tomorrow[\s\S]*S1 E5',page.inner_text('main')) is not None);picture('calendar')
        ok('what happens to the height channels',js('''[heights("TrueHD Atmos 7.1","true-hd",{format:"pcm","channel-count":8},"libgav"),heights("TrueHD Atmos 7.1","true-hd",{format:"spdif"}),heights("English","eac3-joc",{format:"pcm","channel-count":2},"c2.dolby.eac3.decoder"),heights("EAC3 Atmos","eac3",{format:"pcm","channel-count":12}),heights("DTS-X 7.1","dts",{format:"pcm","channel-count":6}),heights("AC3 5.1","ac3",{format:"pcm","channel-count":6})]''')==['Not used, plays as 7.1','Sent to the receiver',"Up to this device's Dolby decoder",'Used','Not used, plays as 5.1',''])
        ok('a computer has keyboard settings',js('KEYS'))
        # On a phone: search is a button that grows, and a title's page keeps its words off the picture
        page.set_viewport_size({'width':390,'height':844});page.goto(base+'/#/');page.reload();page.wait_for_selector('section .row .card');page.wait_for_timeout(400)
        wide=lambda:js("$('find').getBoundingClientRect().width");ok('search is a round button, and not a tab',wide()<50 and page.locator('#side a:has-text("Search")').count()==0,wide());page.click('#find input');page.keyboard.type('harbor');until('it grows and finds',lambda:wide()>330 and page.locator('#found a:has-text("Harbor Lights")').count()>0);picture('phone-search')
        page.keyboard.press('Escape');js("document.activeElement.blur(),0");page.click('#you');page.wait_for_selector('dialog[open] a:has-text("Settings")');ok('the round button has the rest',page.locator('#side a:visible:has-text("Settings")').count()==0);picture('phone-you');page.click('dialog a:has-text("Settings")');page.wait_for_selector('h1:text-is("Settings")');page.goto(base+'/#/');page.wait_for_selector('section .row .card');page.fill('#find input','harbor');page.wait_for_selector('#found a:has-text("Harbor Lights")');page.wait_for_timeout(900)
        page.click('#found a:has-text("Harbor Lights")');page.wait_for_selector('.hero .labels');page.wait_for_timeout(900);r=js("['.hero h1','.hero .facts','.hero .main','.labels'].map(s=>{const b=document.querySelector(s).getBoundingClientRect();return [Math.round(b.top),Math.round(b.bottom)]})")
        ok('the title is whole, and the rest is below it in order',r[0][0]>60 and all(a[1]<=b[0]+2 for a,b in zip(r,r[1:])),r);ok('the buttons fit in one row',js("new Set([...document.querySelectorAll('.labelled:not(.party)')].map(b=>Math.round(b.getBoundingClientRect().top))).size===1&&document.documentElement.scrollWidth<=innerWidth"));picture('phone-title')
        title_=js('location.hash');page.goto(base+'/#/foryou');page.wait_for_selector('section .row .card');ok('For You has suggestions',page.locator('section h2').count()>0,page.locator('section h2').all_inner_texts());picture('phone-foryou');page.goto(base+'/#/');page.wait_for_selector('.adjust');page.click('section .to-all >> nth=0');page.wait_for_selector('.grid .card');ok("a row's title leads to its library",js("location.hash.startsWith('#/lib/')"));page.goto(base+'/'+title_);page.wait_for_selector('.hero .main');page.wait_for_timeout(700)
        page.set_viewport_size({'width':800,'height':360});page.wait_for_timeout(400);r=js("[$('find').getBoundingClientRect().bottom,document.querySelector('.hero h1').getBoundingClientRect().top]");ok('held sideways, the title is clear of the search field',r[0]<=r[1],r)
        page.click('.hero .main');until('it plays',lambda:js('!video.paused'));js("wake(),$('quality').click(),0");page.wait_for_selector('dialog[open] .group');ok('and a whole menu fits',js("(d=>d.scrollHeight<=d.clientHeight&&d.querySelectorAll('.group>*').length===4)(document.querySelector('dialog[open]'))"));picture('phone-menu');js("closePlayer(),0");page.set_viewport_size({'width':390,'height':844});page.wait_for_timeout(400)
        # With place enough the sections stay at the side
        page.set_viewport_size({'width':1280,'height':720});page.goto(base+'/#/settings');page.wait_for_selector('.sections');ok('General opens first',page.inner_text('.section h1')=='General' and js("document.querySelector('.sections [aria-current]').innerText.trim()")=='General');page.click('.sections a:has-text("Playback stats")');page.wait_for_selector('.section h1:has-text("Playback stats")');ok('and the others stay there',page.locator('.sections a:has-text("General")').is_visible() and not page.locator('.section .titlebar a').is_visible());picture('settings-sides')
        page.set_viewport_size({'width':800,'height':360});page.wait_for_selector('.sections',state='detached')
        page.goto(base+'/#/settings');page.wait_for_selector('a[href="#/settings/stats"]');js("scrollTo(0,400),0");page.wait_for_timeout(200);was_=js('scrollY');js("document.querySelector('a[href=\"#/settings/stats\"]').click(),0");page.wait_for_selector('h1:has-text("Playback stats")');page.click('main .round >> nth=0');page.wait_for_selector('h1:text-is("Settings")');until('back at the same spot',lambda:js('scrollY')==was_ and was_>0);page.set_viewport_size({'width':390,'height':844})
        page.goto(base+'/#/');page.wait_for_selector('section .row .card');page.click('section .row .card >> nth=0');page.wait_for_selector('.leave')
        page.click('.leave');until('and a way back',lambda:js("location.hash")=='#/')
        page.set_viewport_size({'width':360,'height':740});picture('phone');ok('the menu fits on a small phone',js("[...document.querySelectorAll('#side a')].every(a=>a.scrollWidth<=a.clientWidth+1&&a.getBoundingClientRect().right<=innerWidth)&&document.documentElement.scrollWidth<=innerWidth"));page.set_viewport_size({'width':1280,'height':720})
        # From one title to the next: others like it, the people in it, collections and playlists
        page.goto(base+'/#/');page.click('section .row .card >> nth=0');page.wait_for_selector('.cast a')
        until('others like it',lambda:page.locator('section[aria-label="More like this"] .card').count()==2);picture('like')
        page.click('.cast a:has-text("Ann Lee")');until('what else someone is in',lambda:page.inner_text('h1')=='Ann Lee' and page.locator('.grid .card').count()==3);picture('person')
        page.goto(base+'/#/lib');page.wait_for_selector('nav.tabs a:has-text("Playlists")');page.click('nav.tabs a:has-text("Collections")');page.wait_for_selector('.card:has-text("Harbor Saga")');ok('collections',page.locator('nav.tabs a').count()==4);picture('collections')
        page.goto(base+'/#/lib');until('the library',lambda:js("document.body.dataset.page")=='lib');js("document.querySelector('.grid').dataset.same='1',0");js("news.set(cardOf.get(document.querySelector('.grid .card')).id,{seen:true,percent:0}),0");page.click('.grid .card >> nth=0');page.wait_for_selector('.hero');page.go_back();until('back to a list, it is still the same one',lambda:page.locator('.grid[data-same] .card').count()>0);ok('which knows what was watched',page.locator('.grid .card >> nth=0').locator('.seen').count()==1)
        page.goto(base+'/#/');page.wait_for_selector('section .row .card');page.wait_for_timeout(1200);js("document.querySelector('section .row').dataset.old='1',store.set('home',''),scrollTo(0,120),document.dispatchEvent(new Event('visibilitychange')),0");page.wait_for_timeout(900);ok('a short look elsewhere changes nothing',page.locator('[data-old]').count()==1)
        js("leftAt=Date.now()-11*6e4,document.dispatchEvent(new Event('visibilitychange')),0");until('after a while Home is new',lambda:page.locator('[data-old]').count()==0);ok('at the same place',abs(js('scrollY')-120)<3,js('scrollY'))
        page.goto(base+'/#/settings');page.wait_for_selector('.grid',state='detached');page.goto(base+'/#/lib');page.wait_for_selector('.grid .card');ok('and a new one after the settings',page.locator('.grid[data-same]').count()==0)
        page.goto(base+'/#/lib');page.wait_for_selector('.letters');ok('how many there are',page.inner_text('.many').split()==['2','titles'],page.inner_text('.many'));page.click('.letters button:text-is("P")');until('from a letter on',lambda:page.locator('.grid .card').count()==1 and 'Paper Moons' in page.inner_text('.grid'));picture('letters');page.click('.letters button:text-is("#")');until('and from the start',lambda:page.locator('.grid .card').count()==2)
        page.hover('.grid .card >> nth=0');page.click('.grid .card >> nth=0 >> .go-now');until('a poster plays at once',lambda:js('video.currentTime>.3'));js('closePlayer(),0');page.goto(base+'/#/sets/collection');page.wait_for_selector('.card:has-text("Harbor Saga")')
        page.click('.card:has-text("Harbor Saga")');until('what is in one',lambda:page.locator('.grid .card').count()==3)
        page.goto(base+'/#/sets/playlist');page.click('.card:has-text("Friday night")');page.wait_for_selector('button:has-text("Play all")');picture('playlist');page.click('button:has-text("Play all")')
        until('a playlist plays',lambda:js("video.currentTime>.5&&watching.item.id==='Df1'"));js('video.currentTime=119.5');until('and says what is next',lambda:'Up next' in page.inner_text('#people'),20);js('upNext.go()');until('goes on with it',lambda:js("video.currentTime>.3&&watching.item.id==='Df2'"))
        # The sleep timer
        js('MENUS.more()');page.click('dialog.pop button:has-text("Sleep timer")');picture('sleep');page.click('dialog.pop button:has-text("In 15 minutes")');ok('says when',js('sleepSays()')=='In 15 minutes');js('sleepAt=Date.now()-1');until('it stops by itself',lambda:js('video.paused&&sleepAt===null'));js("video.play();sleepAt='end';video.currentTime=119.6;1")
        until('or after this one',lambda:js('video.ended&&sleepAt===null'),20);page.wait_for_timeout(800);ok('without a next one',js("!upNext"));js("$('close').click()")
        # How subtitles look
        page.goto(base+'/#/settings/playback');page.wait_for_selector('label:has-text("Subtitle size") select');page.select_option('label:has-text("Subtitle size") select','200');page.select_option('label:has-text("Subtitle color") select','#ffe566');picture('words')
        ok('big and yellow',js("inLook('x\\nStyle: Default,Arial,16,&Hffffff,&Hffffff,&H0')").endswith('Style: Default,Arial,32,&H66e5ff,&Hffffff,&H0'),js("inLook('x\\nStyle: Default,Arial,16,&Hffffff,&Hffffff,&H0')"));ok('styled ones stay',js("inLook('Style: Sign,Arial,16,&Hffffff,')")=='Style: Sign,Arial,16,&Hffffff,')
        # Signing in with a code
        page.goto(base+'/#/connect/jellyfin');page.wait_for_selector('button:has-text("Use a code")');page.click('button:has-text("Use a code")');ok('asks for the address first','address first' in page.inner_text('main'));page.fill('main input >> nth=0','127.0.0.1:8961');page.click('button:has-text("Use a code")')
        page.wait_for_selector('.code');ok('shows the code',page.inner_text('.code')=='482 913');picture('code');until('and comes in by itself',lambda:js("location.hash==='#/'&&api('/api/connections').then(d=>d.connections.length===2)"),20)
        js("api('/api/connections').then(d=>api('/api/connections',{remove:d.connections[1].id}))");page.goto(base+'/#/');page.reload();page.wait_for_selector('section .row .card')
        # A small player while browsing, another language on top, night mode, and the trailer in the banner
        page.goto(base+'/#/');page.wait_for_selector('.featured');until('the trailer plays in the banner',lambda:js("!!document.querySelector('.teaser')&&document.querySelector('.teaser').currentTime>.3&&document.querySelector('.teaser').muted"),20);picture('banner')
        page.click('section .row .card >> nth=0');page.wait_for_selector('.labels');ok('and stops with the page',js("!document.querySelector('.teaser')"));page.click('.hero .main');until('plays',lambda:js('video.currentTime>.5'))
        page.click('#shrink');ok('in the corner',js("(b=>b.right<=innerWidth-20&&b.bottom<=innerHeight-20&&b.width===400)(box.getBoundingClientRect())"));t=js('video.currentTime');page.click('#side a:visible:has-text("Movies")');page.wait_for_selector('.grid .card');until('the film goes on',lambda:js(f"!box.hidden&&mini&&!video.paused&&video.currentTime>{t+.5}"));picture('mini')
        page.keyboard.press(' ');page.wait_for_timeout(200);ok('the keyboard belongs to the page',js('!video.paused'));page.hover('#player');page.click('.small button >> nth=1');until('pauses there',lambda:js('video.paused'));page.click('.small button >> nth=1');page.click('.small button >> nth=0');ok('and big again',js("!mini&&!box.classList.contains('tucked')&&document.body.classList.contains('watching')"))
        js("$('shrink').click()");page.click('.grid .card:has-text("Paper Moons")');page.wait_for_selector('h1:has-text("Paper Moons")');page.click('.hero .main');until('another film is big',lambda:js("!mini&&watching.item.id==='Df2'&&video.currentTime>.3"));js("$('shrink').click()");page.hover('#player');page.click('.small button >> nth=2');ok('or it stops',js('box.hidden&&!mini'))
        # What people choose under Video playback
        js("closePlayer(),0");page.goto(base+'/#/settings/playback');page.wait_for_selector('text=Skip credits automatically');picture('playback')
        page.locator('label:has-text("Rewind on resume") select').select_option('10');page.locator('label:has(b:text-is("Forward")) select').select_option('15');page.locator('label:has-text("Skip credits automatically") input').check();page.locator('label:has-text("Remember playback speed") input').check();page.locator('label:has-text("Automatic sleep timer") select').select_option('30');page.locator('label:has(b:text-is("Next episode")) select').select_option('-1')
        ok('the choices are kept',js("JSON.stringify([prefs.rewind,prefs.ahead,prefs.skipCredits,prefs.keepSpeed,prefs.sleep,prefs.nextIn])")=='[10,15,true,true,30,-1]',js('JSON.stringify(prefs)'))
        js("setPref('speed',1.5),0");page.goto(base+'/#/');page.click('section .row .card >> nth=0');page.click('.hero .main');until('plays',lambda:js('video.currentTime>.5'));ok('as fast as last time, with a sleep timer',js("video.playbackRate===1.5&&sleepAt>Date.now()+29*6e4"))
        js("setSpeed(1),seekTo(40),0");until('there',lambda:js('!video.seeking&&video.currentTime>=40'));page.hover('#player');ok('the button says how far',page.get_attribute('#forward','aria-label')=='Forward 15 seconds' and js("$('forward').textContent")=='15');picture('skip-15');page.click('#forward');until('and goes that far',lambda:js('!video.seeking&&video.currentTime>=55&&video.currentTime<60'))
        js("watching.item.marks=[{kind:'credits',from:60,to:80}],0");until('credits go by themselves',lambda:js('video.currentTime>=80'),15);ok('resuming starts a little earlier',js('early(100)')==90 and js('early(4)')==0);js("closePlayer(),0");ok('the speed is normal again for rooms',js('speed')==1)
        js("getItem(home.rows[0].items[0].server,'De1').then(i=>openPlayer(titleOf(i),{server:i.server,id:i.id},0,i)),0");until('an episode plays',lambda:js('video.currentTime>.5'));js("setSpeed(1),seekTo(118),0");until('the next one waits for them',lambda:js("$('people').textContent").startswith('Up next: '),20);page.wait_for_timeout(2500);ok('and keeps waiting',js("watching.item.id")=='De1');js("setPref('nextIn',0),closePlayer(),0")
        js("getItem(home.rows[0].items[0].server,'De1').then(i=>openPlayer(titleOf(i),{server:i.server,id:i.id},110,i)),0");until('an episode plays',lambda:js('video.currentTime>110'));until('or the next one comes at once',lambda:js("watching?.item.id==='De2'&&video.currentTime>.3"),25)
        # While watching: the description in a pause, a bit back after it, the wheel, and the shape of the picture
        js("closePlayer(),usePrefs({}),sleepAt=null,0");page.goto(base+'/#/settings/playback');page.wait_for_selector('label:has(b:text-is("Picture")) select')
        page.locator('label:has-text("Show description when paused") input').check();page.locator('label:has-text("Rewind after pausing") select').select_option('5');page.locator('label:has-text("Mouse wheel") select').select_option('volume');page.locator('label:has(b:text-is("Picture")) select').select_option('stretch')
        js("getItem(home.rows[0].items[0].server,home.rows[0].items[0].id).then(i=>{i.overview='Two keepers of a lighthouse find a letter that was never sent.';return openPlayer(titleOf(i),{server:i.server,id:i.id},30,i)}),0");until('plays',lambda:js('video.currentTime>31'));ok('stretched',js("getComputedStyle(video).objectFit")=='fill');ok('no description while it plays',js("$('story').hidden"))
        js('toggle(),0');until('what it is about, in a pause',lambda:js("!$('story').hidden&&$('story').textContent.startsWith('Two keepers')"));picture('story');t=js('video.currentTime');js('toggle(),0');until('goes on a little earlier',lambda:js(f"$('story').hidden&&video.currentTime<{t}-3&&!video.paused"))
        js('video.volume=.5');page.mouse.move(640,360);page.mouse.wheel(0,100);until('the wheel makes it quieter',lambda:js('Math.abs(video.volume-.45)<.01'));page.mouse.wheel(0,-100);until('and louder',lambda:js('Math.abs(video.volume-.5)<.01'));js("setPref('wheel','skip'),0");t=js('video.currentTime');page.mouse.wheel(0,-100);until('or skips',lambda:js(f'video.currentTime>{t}+20'));js("video.volume=1,store.set('volume','1'),shapeTo('on'),0")
        js("closePlayer(),usePrefs({}),sleepAt=null,0")
        page.goto(base+'/#/');page.click('section .row .card >> nth=0');page.click('.hero .main');until('plays',lambda:js('video.currentTime>.5'));js("setSecond('3')");until('a second language',lambda:js("!!above?.pen&&!drawing"),20);js("box.classList.add('quiet')");page.wait_for_timeout(400);picture('second')
        tap="for(const t of ['pointerdown','pointerup'])video.dispatchEvent(new PointerEvent(t,{pointerType:'touch',clientX:innerWidth/2})),0"
        js("video.pause(),0");until('paused, with the controls',lambda:js("video.paused&&!box.classList.contains('quiet')"));js(tap);gone=js("box.classList.contains('quiet')");js(tap);ok('a tap hides and shows them while paused too',gone and js("video.paused&&!box.classList.contains('quiet')"));js("video.play(),0")
        js("MENUS.subs()");page.click('.pop button:has-text("Subtitle timing")');page.click('.pop button:has-text("0.1 s later")');page.click('.pop button:has-text("0.1 s later")')
        until('subtitles come later',lambda:js("late.sub===.2&&above.pen.timeOffset===-.2&&box.lastElementChild.querySelector('h2').textContent==='Subtitle timing: 0.2 s later'"));ok('the same button again',js("document.activeElement.textContent.includes('0.1 s later')"),js("document.activeElement.textContent"));picture('subtitle-timing')
        page.click('.pop button:has-text("Default")');ok('and back',js("late.sub===0&&Math.abs(above.pen.timeOffset)===0"));js("box.lastElementChild.close()")
        js('setNight(true)');until('night mode',lambda:js("!!sound&&sound.ctx.state==='running'&&!video.paused&&video.currentTime>.5&&new URL(video.src).origin===location.origin"),20);ok('the second language stays',js("watching.source.second==='3'&&!!above"));js('setNight(false)');js("$('close').click()")
        # A room on a Mizly server: talking, faces, and voting on what to watch
        anna=page;page.goto(base+'/#/');page.wait_for_selector('section .row .card');room=js("getItem(home.rows[0].items[0].server,'Df1').then(async i=>{const made=await api('/api/room/new',roomPick(i));setHosting({...made,name:'Anna',server:i.server,id:i.id,show:null});location.hash='#/room/'+made.room;return made.room})")
        page.wait_for_selector('.lobby');ben=fresh();page.goto(base+'/#/room/'+room);page.wait_for_selector('form.gate input');page.fill('form.gate input','Ben');page.click('form.gate button.main');page.wait_for_selector('.talk')
        page.fill('.say input','Hello <b>Anna</b>');page.press('.say input','Enter');page=anna;until('the other one reads it',lambda:'Hello <b>Anna</b>' in page.inner_text('.lines') and 'Ben' in page.inner_text('.lines'))
        page.fill('.say input','half a sen');page.evaluate("0");ben.click('.moods button >> nth=0');until('a face floats by',lambda:js("!!document.querySelector('.lobby .face')"));ok('nothing typed gets lost',js("talkWords.value==='half a sen'&&document.activeElement===talkWords"))
        ben.click('button:has-text("Suggest something")');ben.fill('dialog input','moons');ben.wait_for_selector('dialog .group button');ben.click('dialog .group button >> nth=0');until('a suggestion',lambda:'Paper Moons' in page.inner_text('.wishes'))
        page.click('.wishes button[data-wish]');until('votes',lambda:ben.inner_text('.wishes button[data-wish]').strip()=='2');picture('lobby');page.set_viewport_size({'width':390,'height':800});picture('lobby-phone');page.set_viewport_size({'width':1280,'height':720})
        page.click('.wishes button:has-text("Pick")');until('the host picks it',lambda:'Paper Moons' in ben.inner_text('.lobby h1') and not page.locator('.wishes [data-wish]').count())
        page.fill('.say input','');page.click('.lobby .main');until('it starts for both',lambda:js('video.currentTime>.5') and ben.evaluate('video.currentTime>.5'),25)
        page.click('#chat');page.fill('#player .say input','Here it comes');page.press('#player .say input','Enter');until('a bubble over the film',lambda:'Here it comes' in ben.inner_text('.bubbles') and ben.inner_text('#chat').strip()=='1');ben.evaluate("$('chat').click()");ben.click('#player .moods button >> nth=1');until('a face over the film',lambda:js("!!document.querySelector('.floats .face')"));picture('chat')
        page.keyboard.press('Space');page.wait_for_timeout(300);ok('a space is only a space',js('!video.paused'));js("location.hash='#/'");page.wait_for_timeout(300);js("leaveRoom();setHosting(null)");ben.close();page=anna;page.goto(base+'/#/');page.reload();page.wait_for_selector('section .row .card')
        # Playing on a TV that has no Mizly
        bg('python3',HERE+'/tv.py','Bedroom TV')
        page.goto(base+'/#/');page.click('section .row .card >> nth=0');page.wait_for_selector('.labels');page.click('.hero .main');until('plays here first',lambda:js('video.currentTime>.5'));js('video.currentTime=50');until('further on',lambda:js('video.currentTime>50.2'))
        js("$('devices').click()");until('the TV is found',lambda:'Bedroom TV' in page.inner_text('dialog.pop'));picture('tvs');page.click('dialog.pop button:has-text("Bedroom TV")')
        until('it goes on there',lambda:js("box.hidden&&casts[0]?.state?.at>=50&&!casts[0].state.paused&&!!remote"));until('and says where',lambda:re.search(r'On Bedroom TV[\s\S]*0:5\d',page.inner_text('.remote')) is not None);picture('on-tv')
        page.click('.remote [aria-label=Pause]');until('paused from here',lambda:js('casts[0].state.paused'));page.wait_for_timeout(1500);ok('stays so',js('casts[0].state.paused'))
        js("(l=>{l.value=90;l.dispatchEvent(new Event('change'))})(document.querySelector('.remote [aria-label=Position]'))");until('skips',lambda:js('casts[0].state.at>=89.9'))
        page.click('.remote button:has-text("Move here")');until('and back again',lambda:js("!box.hidden&&video.currentTime>=89&&!casts[0].state"));js("$('close').click()")
        # Kids mode
        page.goto(base+'/#/settings/profiles');page.click('text=Kids mode');page.wait_for_selector('dialog select');page.select_option('dialog select','10');page.fill('dialog input','1234');picture('kids-on');page.click('dialog button.main')
        until('a child has a shorter menu',lambda:{'Home','Search','Profiles'}<=(has:=set(page.inner_text('#side').split())) and not has&{'Settings','Watchlist','Calendar'} and not page.locator('#you').is_visible())
        until('and only what fits',lambda:'Harbor Lights' in page.inner_text('main') and 'Paper Moons' not in page.inner_text('main'));picture('kids-home')
        page.goto(base+'/#/settings/servers');until('settings lead nowhere',lambda:'Turn off kids mode' in page.inner_text('main') and 'Den' not in page.inner_text('main'))
        page.goto(base+'/#/party');until('nor do rooms',lambda:js('location.hash')=='#/')
        page.goto(base+'/#/lib');until('the library too',lambda:page.locator('.grid .card').count()==1)
        page.click('.grid .card');page.wait_for_selector('.labels');ok('no way to rooms or trailers',not page.locator('button:has-text("Watch together"),button:has-text("Trailer")').count())
        page.click('.hero .main');until('it plays',lambda:js('video.currentTime>.5'));js("$('close').click()")
        page.click('#side a:has-text("Profiles")');page.click('text=Turn off kids mode');page.wait_for_selector('.keypad')
        for k in '4321':page.keyboard.press(k)
        until('a wrong PIN',lambda:"isn't right" in page.inner_text('.gate .bad'));picture('kids-off')
        for k in '1234':page.keyboard.press(k)
        until('everything is back',lambda:'Paper Moons' in page.inner_text('main'))
        # Downloads
        page.goto(base+'/#/');page.click('section[aria-label="Recently Added in Movies"] .card >> nth=1');page.wait_for_selector('.labels');page.click('button:has-text("Download")')
        page.wait_for_selector('dialog .group');ok('says how big',re.search('About|with every',page.inner_text('dialog')) is not None,page.inner_text('dialog').replace(chr(10),' '));picture('download');page.click('dialog .group button >> nth=0')
        until('it downloads',lambda:page.locator('button:has-text("Downloaded")').count()==1,30)
        page.goto(base+'/#/search/Lantern');page.click('.grid .card');page.wait_for_selector('.eps a');ok('its button says which episode',re.search(r'(Play|Resume) S\d+, E\d+',page.inner_text('.hero .main')),page.inner_text('.hero .main'));page.click('button:has-text("Download season")');page.wait_for_selector('dialog .group');page.click('dialog .group button >> nth=0')
        page.click('button:has-text("Auto-download")');page.click('dialog button:has-text("original")');until('follows a show',lambda:page.locator('button:has-text("Auto-downloading")').count()==1);js("api('/api/downloads/check',{})");page.wait_for_timeout(700)
        page.goto(base+'/#/settings/downloads');until('a whole season, and nothing twice',lambda:len(re.findall(r'\d MB',page.inner_text('main .section .group >> nth=0')))==4 and 'download automatically' in page.inner_text('main'),30);picture('downloads')
        den.kill();den.wait();page.goto(base+'/#/');page.reload()
        until('without internet, what is here still shows',lambda:page.locator('section[aria-label="On this device"] .card').count()==4,30);picture('offline')
        js("store.set('home','')");page.reload();until('also without the page from last time',lambda:page.locator('section[aria-label="On this device"] .card').count()==4,30)
        page.click('section[aria-label="On this device"] .card:has-text("Paper Moons")');page.wait_for_selector('.labels',timeout=20000);page.click('.hero .main')
        until('and plays',lambda:js("video.currentTime>1&&!video.paused&&$('how').textContent.includes('on this device')"),20);js("video.currentTime=70");until('further on too',lambda:js('video.currentTime>70.5'));js("$('close').click()")
        until('it goes on from there',lambda:'min left' in page.inner_text('.hero .main'))
        page.goto(base+'/#/');page.click('section[aria-label="On this device"] .card:has-text("Lantern Street") >> nth=2');page.wait_for_selector('.labels',timeout=20000)
        page.click('.hero .main');until('an episode',lambda:js("video.currentTime>.5"),20);js("video.currentTime=119.3");until('and the next one after it',lambda:js("watching&&video.currentTime>.5&&video.currentTime<100"),40);js("$('close').click()")
        page.goto(base+'/#/settings/downloads');page.wait_for_selector('main .section .group');page.click('main .section .group button:has-text("Paper Moons")');page.click('dialog .danger');page.click('dialog .danger')
        until('removing one',lambda:page.locator('main .section .group button').count()==3)
        den=bg('python3',HERE+'/den.py','8961','Den','120','f1,f2',T+'/film.mp4',T+'/tile.jpg');time.sleep(1)
        # Themes, and menus in another language
        fresh();page.wait_for_selector('section .row .card');page.goto(base+'/#/settings/themes');page.click('.themes button:has-text("Ember")');ok('a theme',js("getComputedStyle(document.body).backgroundColor")=='rgb(23, 16, 13)' and js("getComputedStyle(document.documentElement).getPropertyValue('--main')")=='#ff9a5c');picture('themes')
        page.click('.themes button:has-text("Aurora")');ok('a theme with lights behind it',js("getComputedStyle(document.body,'::before').backgroundImage").count('radial-gradient')==2);picture('sky-themes')
        for who in ('galaxy','sunset'):js(f"setPref('theme','{who}'),0");page.goto(base+'/#/');page.wait_for_selector('section .row .card');page.wait_for_timeout(900);picture('sky-'+who)
        js("scrollTo(0,500),0");picture('sky-scrolled');page.set_viewport_size({'width':412,'height':880});js("scrollTo(0,0),0");page.wait_for_timeout(300);picture('sky-phone');page.set_viewport_size({'width':1280,'height':720})
        js("document.body.classList.add('watching'),0");ok('off while a film shows',js("getComputedStyle(document.body,'::before').display")=='none');js("document.body.classList.remove('watching'),0");page.goto(base+'/#/settings/themes');page.click('.themes button:has-text("Ember")');ok('and gone with another theme',js("getComputedStyle(document.body,'::before').content")=='none')
        js("closePlayer(),0");page.goto(base+'/#/settings/appearance');page.wait_for_selector('text=Blue light filter')
        # Animations: what they choose counts, and otherwise what the device says
        slow=lambda:js("getComputedStyle(document.querySelector('.section a')).transitionDuration+getComputedStyle(document.querySelector('#side a')).transitionDuration")
        page.locator('label:has(b:text-is("Animations")) select').select_option('none');ok('nothing moves',js('calm.matches') and '0.2s' not in slow());page.emulate_media(reduced_motion='reduce')
        page.locator('label:has(b:text-is("Animations")) select').select_option('full');ok('or everything does',not js('calm.matches') and '0.2s' in slow());page.locator('label:has(b:text-is("Animations")) select').select_option('');ok('as the device says',js("calm.matches&&document.documentElement.dataset.motion==='none'"));page.emulate_media(reduced_motion='no-preference');until('also when that changes',lambda:js("!document.documentElement.dataset.motion"))
        def white():   # the color of a white spot on the screen
            js("document.body.append(Object.assign(document.createElement('i'),{id:'spot',style:'position:fixed;inset:300px auto auto 900px;width:20px;height:20px;z-index:50;background:#fff'})),0");page.wait_for_timeout(200);page.screenshot(path=T+'/w.png');P and page.screenshot(path=P+'/w.png');js("document.getElementById('spot').remove(),0");b_,g_,r_=cv2.imread(T+'/w.png')[310,910];return int(r_),int(g_),int(b_)
        w_=white();ok('white is white',w_==(255,255,255),w_);page.locator('label:has-text("Blue light filter") select').select_option('on');page.locator('label:has-text("Warmth") select').select_option('3');r_,g_,b_=white();ok('and warm at night',r_>250 and 155<=b_<=170,(r_,g_,b_));picture('warm')
        js("const now=Date.prototype.getHours;Date.prototype.getHours=()=>23;setPref('warm','evening');window.late_='warm' in document.documentElement.dataset;Date.prototype.getHours=()=>12;wearWarm();window.noon_='warm' in document.documentElement.dataset;Date.prototype.getHours=now,0");ok('in the evening only',js('late_&&!noon_'));js("setPref('warm',''),0");page.goto(base+'/#/settings/themes');page.wait_for_selector('.themes')
        # Making it your own: once after the first server, and then whenever someone wants
        js("usePrefs({}),enter('jellyfin','127.0.0.1:8961','x','x'),0");page.wait_for_selector('text=Use the default settings');picture('yours-0');page.click('text=Customize');page.wait_for_selector('h1:has-text("Pick your colors")');ok('the steps come after the first server',js("$('side').checkVisibility()")==False and page.locator('.look-like').count()==1)
        page.click('.yours .themes button:has-text("Galaxy")');ok('a color shows at once',js("prefs.theme")=='galaxy');picture('yours-1');page.click('.yours .go .main');page.wait_for_selector('.styles')
        corner=lambda:js("parseFloat(getComputedStyle(document.querySelector('.yours .go .main')).borderTopLeftRadius)")
        was=corner()
        for who in ('Sharp','Bubble','Glass','Lines'):
            page.click(f'.styles button:has-text("{who}")');page.wait_for_timeout(200);picture('yours-'+who.lower())
            if who=='Sharp':ok('a style changes the corners',corner()<7<was,(was,corner()))
        page.click('.yours .go .main');page.wait_for_selector('h1:has-text("Your menu")');page.locator('label:has-text("Menu position") select').select_option('side');ok('a small menu at the side',js("(r=>r.width<r.height)(document.querySelector('.look-like .rail').getBoundingClientRect())"));page.locator('label:has-text("Menu position") select').select_option('');page.locator('label:has-text("Surprise me") input').check();ok('the small Home follows',js("document.querySelector('.look-like .rail').getBoundingClientRect().width>document.querySelector('.look-like .rail').getBoundingClientRect().height"));picture('yours-menu')
        page.click('.yours .go .main');page.wait_for_selector('h1:has-text("Your Home page")');picture('yours-3');page.click('.yours .go .main');page.wait_for_selector('h1:has-text("Playback")');picture('yours-4');page.click('.yours .go button:has-text("Back")');page.wait_for_selector('h1:has-text("Your Home page")')
        ok('skipping is there at every step',page.locator('.skip').is_visible());page.click('.yours .go .main');page.click('text=Start watching');page.wait_for_selector('section .row .card');ok('then Home, as chosen',js("prefs.welcomed&&document.documentElement.dataset.style==='lines'"));picture('yours-home')
        js("enter('jellyfin','127.0.0.1:8961','x','x'),0");page.wait_for_timeout(1500);ok('and not again',js('location.hash')=='#/');js("usePrefs({}),enter('jellyfin','127.0.0.1:8961','x','x'),0");page.click('text=Use the default settings');page.wait_for_selector('section .row .card');ok('the default settings lead Home, and it stays away',js("location.hash==='#/'&&prefs.welcomed"));js("setPref('style','soft'),0");page.goto(base+'/#/settings/themes');page.wait_for_selector('.themes')
        # The menu on top, without some buttons, and a Home of wide pictures
        page.goto(base+'/#/settings/buttons');page.wait_for_selector('.look-like');page.locator('label:has(b:text-is("Menu position")) select').select_option('side');ok('the menu is at the side',js("(r=>r.width<120&&r.height>600)($('side').getBoundingClientRect())"));
        page.locator('label:has(b:text-is("Side menu")) select').select_option('wide');ok('or wide, with the libraries in it',js("$('side').getBoundingClientRect().width>200&&[...document.querySelectorAll('#side .in-wide,#side .on-top')].some(a=>a.checkVisibility())"));page.locator('label:has(b:text-is("Side menu")) select').select_option('open');page.mouse.move(700,400);until('or it opens',lambda:js("$('side').getBoundingClientRect().width<120"));page.hover('#side a >> nth=0');until('when pointed at',lambda:js("$('side').getBoundingClientRect().width>200"));picture('side-open');page.mouse.move(700,400);page.locator('label:has(b:text-is("Side menu")) select').select_option('')
        page.click('button[aria-label="Move For You up"]');ok('its buttons in their own order',js("(a=>a.indexOf('#/foryou')<a.findIndex(h=>h.startsWith('#/lib')))([...document.querySelectorAll('#side a')].map(a=>a.hash))"));page.click('button[aria-label="Move For You down"]')
        page.locator('label:has(b:text-is("Menu position")) select').select_option('');page.locator('label:has(b:text-is("Surprise me")) input').check();ok('the menu is on top',js("(r=>r.width>1200&&r.height<90)($('side').getBoundingClientRect())"));page.get_by_label('Show Libraries').uncheck();page.locator('label:has(b:text-is("Background")) select').select_option('light')
        ok('a button less, and one more',page.locator('#side a:has-text("Libraries")').count()==0 and page.locator('#side a:has-text("Surprise me")').count()==1);picture('menu')
        ok('a screen with many dots gets sharper posters',js("(()=>{const was=devicePixelRatio;const at=d=>{Object.defineProperty(window,'devicePixelRatio',{value:d,configurable:true});return sharper('')};const got=[at(1),at(3)];at(was);return got})()")==['','2'])
        js("api('/api/prefs').then(p=>api('/api/prefs',{...p,keepSpeed:true}))");js("setPref('hero',true),0");page.wait_for_timeout(900);now=js("api('/api/prefs')");ok('what another device chose stays',now.get('keepSpeed')==True and now.get('hero')==True,now);js("setPref('keepSpeed',undefined),setPref('hero',undefined),0");page.wait_for_timeout(700)
        page.goto(base+'/#/settings/home');page.wait_for_selector('.look-like');page.locator('label:has(b:text-is("Rows")) select').select_option('wide');picture('home-wide');page.locator('label:has(b:text-is("Featured banner")) input').uncheck();picture('home-plain')
        names=js("home.rows.map(r=>r.title)");last=names[-1];page.get_by_label(f'Show {names[0]}',exact=True).uncheck();page.click(f'button[aria-label="Move {last} up"]')
        page.goto(base+'/#/');page.wait_for_selector('section .row .card');shown=[t.strip() for t in page.locator('main section h2').all_inner_texts()];ok('a row less on Home',len(names)>1 and names[0] not in shown and last in shown,shown)
        page.goto(base+'/#/settings/home');page.get_by_label(f'Show {names[0]}',exact=True).check();ok('and the order is theirs',js("prefs.rowOrder").index(last)==len(names)-2 and not js("prefs.rowsOff?.length"),js("prefs.rowOrder"))
        page.goto(base+'/#/');page.wait_for_selector('section .row .wide');ok('Home has no big picture, and wide ones',page.locator('.hero').count()==0 and page.locator('section .row .card:not(.wide)').count()==0,page.locator('.hero').count());picture('home-top')
        # Titles and text, and the other small pages
        page.goto(base+'/#/settings/titles');page.wait_for_selector('.look-like');small=js("parseFloat(getComputedStyle(document.documentElement).fontSize)");page.locator('label:has-text("Text size") select').select_option('120');ok('larger text',abs(js("parseFloat(getComputedStyle(document.documentElement).fontSize)")/small-1.2)<.01);picture('titles')
        ok('the menu still fits',js("[...document.querySelectorAll('#side a')].every(a=>a.scrollWidth<=a.clientWidth+1)"));page.locator('label:has-text("Titles under posters") input').uncheck();page.click('.look .tabs button:has-text("Library")');ok('no names in the small library',page.locator('.look-like small').count()==0);picture('titles-library')
        page.click('.look .tabs button:has-text("Player")');page.wait_for_selector('.look-like .line');picture('titles-player');page.locator('label:has-text("Text size") select').select_option('100');page.locator('label:has-text("Title page background") select').select_option('none')
        page.goto(base+'/#/lib');page.wait_for_selector('.grid .card');ok('nor in a library',js("document.querySelector('.grid .card>b').offsetWidth")==1);picture('no-names');page.click('.grid .card >> nth=0',position={'x':20,'y':60});page.wait_for_selector('.hero h1');page.wait_for_timeout(900);ok('a title without a picture',js("[...document.querySelectorAll('.scene')].every(s=>!s.offsetWidth)"));picture('no-scene');page.goto(base+'/#/');page.wait_for_selector('section .row .wide')
        page.click('#side a:has-text("Surprise me")');until('a surprise',lambda:js("location.hash.startsWith('#/item/')") and page.locator('.hero h1').count()==1);js("usePrefs({welcomed:true}),0");page.goto(base+'/#/settings/themes');page.wait_for_selector('.themes');ok('and back as it was',page.locator('#side a:has-text("Surprise me")').count()==0 and page.locator('#side a:visible:has-text("Movies")').count()==1)
        page.fill('main form input','#ffffff,#000000');page.click('main form button');until('a code of your own, made readable',lambda:js("prefs.theme==='#ffffff,#000000'&&light(themeOf(prefs.theme).ground)<.036&&light(themeOf(prefs.theme).main)>.2"));page.click('.themes button:has-text("Charcoal")');page.wait_for_timeout(600)
        # Discord, with a made-up player that says it plays
        page=b.new_context(viewport={'width':1280,'height':720}).new_page();page.set_default_timeout(12000);page.on('pageerror',lambda e:print('   PAGE ERROR',e))
        page.add_init_script("window.shown=[];window.mizlyPlayer={settings:{},on:f=>{window.tell=f},load(){setTimeout(()=>{for(const [name,data] of [['duration',120],['loaded'],['ready'],['time-pos',30]])tell({name,data})},50)},stop(){},set(){},discord:o=>shown.push(o)}")
        page.route('**/api/discord',lambda r:r.fulfill(json={'id':'123456789012345678'}));page.goto(at);page.wait_for_selector('section .row .card')
        page.evaluate("location.hash='#/settings/services',0");page.wait_for_selector('main label:has-text("Discord")');picture('discord')
        start="getItem(home.rows[0].items[0].server,home.rows[0].items[0].id).then(i=>openPlayer('Film',{server:i.server,id:i.id},0,i))"
        page.evaluate("async()=>{home??=await api('/api/home');await "+start+"}");page.wait_for_timeout(2500);ok('Discord hears nothing unless someone wants it',page.evaluate('shown.length')==0);page.evaluate('closePlayer()')
        page.check('main label:has-text("Discord") input');page.evaluate("async()=>{await "+start+"}")
        until('Discord hears what plays',lambda:page.evaluate("shown.length&&shown[0].id==='123456789012345678'&&shown[0].title.length>1&&Math.round((shown[0].end-shown[0].start)/1000)===120&&!JSON.stringify(shown).includes('127.0.0.1')"))
        page.evaluate('closePlayer()');until('and when it ends',lambda:page.evaluate("shown.at(-1)===null"));page.close()
        page=b.new_context(viewport={'width':1280,'height':720},locale='es-ES').new_page();page.set_default_timeout(12000);page.on('pageerror',lambda e:print('   PAGE ERROR',e));page.goto(at);page.wait_for_selector('section .row .card')
        until('the menus are Spanish',lambda:page.inner_text('#side').split('\n')[0]=='Inicio' and page.locator('section[aria-label="Añadido hace poco en Movies"]').count()==1);picture('spanish');page.click('section[aria-label="Añadido hace poco en Movies"] .card >> nth=0');page.wait_for_selector('.cast');until('and a title page',lambda:'Reparto y equipo' in page.inner_text('main') and 'Harbor Lights' in page.inner_text('h1'))
        ok('names stay',js("(theirs.add('Home'),[inTongue('Home'),inTongue('On Golden Pond  1981'),inTongue('Playing On Golden Pond  1981')].join('|'))")=='Home|On Golden Pond  1981|Reproduciendo On Golden Pond  1981');page.click('.hero .main');until('it plays',lambda:js('video.currentTime>.5'));page.click('#more');until('in the player too',lambda:'Temporizador' in page.inner_text('dialog.pop'));picture('spanish-player');js("$('close').click()")
        # A TV's remote moves along the pictures first, and the film follows
        fresh(user_agent='Mozilla/5.0 Chrome/130 MizlyApp/9 TV');page.wait_for_selector('section .row .card');ok('a TV has none',js('!KEYS'));
        # Home there tells about the poster that the remote is on, and keeps its row in place
        place=lambda:js("(s=>Math.round(s.getBoundingClientRect().top)+' '+Math.round(document.activeElement.getBoundingClientRect().left))(document.activeElement.closest('section'))")
        until('the remote starts on a poster',lambda:js("!!document.activeElement.closest('section .card')&&!!document.querySelector('.front h1')"));at,told=place(),js('frontFor');picture('tv-home')
        page.keyboard.press('ArrowDown');until('the next row takes its place',lambda:place().split()[0]==at.split()[0] and js("scrollY>50&&!!document.activeElement.closest('.card')"));page.keyboard.press('ArrowRight');until('and it tells about that one',lambda:js('frontFor')!=told and js("document.querySelectorAll('.front>div').length===1"));page.keyboard.press('ArrowUp');page.wait_for_timeout(600)
        page.click('section .row .card >> nth=0');page.wait_for_selector('.labels');until('the remote starts on Play',lambda:js("document.activeElement.matches('.hero .acts .main')"))
        was_=page.viewport_size;page.set_viewport_size({'width':412,'height':900});js("document.documentElement.dataset.own='',document.body.classList.add('watching'),0");ok('nothing lies over the app\'s own film',js("[document.body,document.documentElement].every(n=>['::before','::after'].every(x=>{const s=getComputedStyle(n,x);return s.content==='none'||s.display==='none'})&&getComputedStyle(n).backgroundImage==='none'&&/, 0\\)$/.test(getComputedStyle(n).backgroundColor))"));js("delete document.documentElement.dataset.own,document.body.classList.remove('watching'),0");page.set_viewport_size(was_);page.keyboard.press('Enter')
        if js('box.hidden'):page.click('.hero .main')
        until('plays on a TV',lambda:js('video.currentTime>.5&&!!strip'));js('document.activeElement.blur()')
        for _ in range(2):page.keyboard.press('ArrowRight')
        ok('waits with the picture',js("video.currentTime<10&&!$('peek').hidden&&+seek.value>58"));until('its picture',lambda:js("$('peek').firstElementChild.style.backgroundImage.includes('blob:')"));picture('tv')
        until('then goes there',lambda:js("video.currentTime>59&&$('peek').hidden"))
        # A TV's screensaver. These pretend servers have no artwork, so it gets some
        js("scene=async()=>{const i=new Image;i.className='scene';i.src='/icon.svg';await i.decode();return i};video.pause();rest()");until('the screensaver',lambda:page.locator('.saver .still').count()==1 and page.inner_text('.saver b')!='');picture('saver');page.keyboard.press('Enter');page.wait_for_timeout(200);ok('any button ends it and does nothing else',js("!saver&&!document.querySelector('.saver')&&video.paused&&!box.hidden"))
        b.close()
finally:
    for p in kill:p.kill()
    shutil.rmtree(T,ignore_errors=True)
print('all good')
