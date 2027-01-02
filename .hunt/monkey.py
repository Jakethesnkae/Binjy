# monkey.py <desk|phone|tv|narrow|top> <seconds> <seed> [lang] : clicks around at random and reports everything that's wrong
import sys,os,re,subprocess,tempfile,glob,time,random,json
from playwright.sync_api import sync_playwright
KIND,SEC,SEED=sys.argv[1],int(sys.argv[2]),int(sys.argv[3]);LANG=sys.argv[4] if len(sys.argv)>4 else '';R=os.environ.get('GITHUB_WORKSPACE','/home/claude/front');B=os.environ.get('BROWSER','chromium');os.makedirs('/tmp/pics',exist_ok=True);PORT=8900+SEED%50
SIZE={'phone':(390,844),'tv':(1920,1080),'narrow':(820,1100)}.get(KIND,(1440,810));UA='Mozilla/5.0 Chrome/130 MizlyApp/9 TV' if KIND=='tv' else 'Mozilla/5.0 (X11; Linux x86_64) Chrome/130'
T=tempfile.mkdtemp();subprocess.run(['go','build','-o',T+'/mizly','./server'],cwd=R,check=True);rnd=random.Random(SEED)
subprocess.run('ffmpeg -v error -f lavfi -i testsrc2=s=640x360:r=24 -f lavfi -i sine=440 -t 120 -c:v libx264 -preset ultrafast -pix_fmt yuv420p -g 24 -c:a aac -movflags +faststart'.split()+[T+'/film.mp4'],check=True);subprocess.run('ffmpeg -v error -f lavfi -i testsrc=s=1600x900:r=1 -frames:v 1'.split()+[T+'/tile.jpg'],check=True);runs=[subprocess.Popen(['python3',R+'/test/den.py',str(PORT),'Den','120','f1,f2',T+'/film.mp4',T+'/tile.jpg'],stderr=subprocess.DEVNULL)]
app=subprocess.Popen([T+'/mizly'],env={**os.environ,'MIZLY_LOCAL':'1','DATA_DIR':T+'/d','MIZLY_PAGES':'http://127.0.0.1:9/'},stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True);runs.append(app)
found={}
try:
    at=app.stdout.readline().split()[1];time.sleep(2)
    with sync_playwright() as w:
        b=getattr(w,B).launch(**({'firefox_user_prefs':{'media.autoplay.default':0}} if B=='firefox' else {}));c=b.new_context(viewport=dict(zip(('width','height'),SIZE)),**({'user_agent':UA} if KIND=='tv' else {}),**({'has_touch':True,'is_mobile':True} if KIND=='phone' and B!='firefox' else {}));p=c.new_page();p.set_default_timeout(25000);last=['start'];trail=[]
        def bad(what):
            k=re.sub(r'\d+','N',what)[:150]
            if k not in found:
                found[k]=(what[:900],list(trail[-5:]));p.screenshot(path=f'/tmp/pics/m-{B}-{KIND}-{SEED}-{len(found)}.png')
        p.on('pageerror',lambda e:('access control' in str(e) or bad('ERROR '+str(e)+' '+str(getattr(e,'stack',''))[:600])));p.on('console',lambda m:m.type=='error' and not re.search(r'Failed to load resource|ERR_|blocked|CORS|NetworkError|WebSocket|establish',m.text) and bad('CONSOLE '+m.text[:300]));p.on('dialog',lambda d:d.dismiss());c.on('page',lambda q:q!=p and q.close())
        p.route_web_socket(re.compile('openwatch'),lambda ws:None);p.goto(at);p.click('text=Jellyfin');p.wait_for_selector('main form');[p.fill(f'main form input >> nth={n}',v) for n,v in enumerate([f'127.0.0.1:{PORT}','x','pw'])];p.click('main form button.main');p.click('text=Use the default settings');p.wait_for_selector('section .row .card');base=re.match(r'https?://[^/]+',p.url)[0]
        if LANG or KIND=='top':p.evaluate(f"usePrefs({{welcomed:true{',lang:%r'%LANG if LANG else ''}{',nav:%r'%'top' if KIND=='top' else ''}}}),0");p.wait_for_timeout(700);p.reload();p.wait_for_selector('section .row .card')
        PICK="""()=>{const top=[...document.querySelectorAll('dialog[open]')].at(-1)??(document.getElementById('player').hidden?document:document.getElementById('player'));const all=[...top.querySelectorAll('a[href],button,select,input')].filter(n=>{if(n.disabled||!n.checkVisibility({opacityProperty:true,visibilityProperty:true}))return false;const r=n.getBoundingClientRect();return r.width>2&&r.height>2&&r.bottom>0&&r.top<innerHeight&&r.left<innerWidth&&r.right>0&&!/^https?:|mizly:/.test(n.getAttribute('href')??'')});window.__all=all;return all.map(n=>(n.ariaLabel||n.innerText||n.placeholder||n.tagName).trim().slice(0,40)+'|'+n.tagName+'|'+(n.type||''))}"""
        end=time.time()+SEC;steps=0
        while time.time()<end:
            try:
                roll=rnd.random()
                if KIND=='tv' and roll<.75:
                    k=rnd.choice(['ArrowUp','ArrowDown','ArrowLeft','ArrowRight','ArrowRight','ArrowDown','Enter','Enter','Escape']);trail.append(k);p.keyboard.press(k)
                elif roll>.72 and KIND!='tv':
                    k=rnd.choice([' ',' ','Tab','Enter','ArrowLeft','ArrowRight','ArrowUp','ArrowDown','Escape','f','m','c','k','j','l']);trail.append(k);p.keyboard.press(k)
                elif roll<.06:trail.append('back');p.evaluate("history.length>2&&history.back(),0")
                elif roll<.1:trail.append('wheel');p.mouse.wheel(0,rnd.choice([400,1500,-800]))
                elif roll<.12:trail.append('Escape');p.keyboard.press('Escape')
                elif roll<.13:trail.append('reload');p.reload()
                else:
                    all=p.evaluate(PICK);ok=[n for n,t in enumerate(all) if not re.search(r'Sign out|Remove|Delete|Disconnect|Abmelden|Entfernen',t)]
                    if not ok:trail.append('nothing to press');bad('NOTHING to press at '+p.evaluate('location.hash'));p.goto(base+'/#/');p.reload();continue
                    n=rnd.choice(ok);name,tag,kind=all[n].rsplit('|',2);trail.append(f'{name!r} at '+p.evaluate('location.hash')[:40])
                    if tag=='SELECT':p.evaluate("([n,r])=>{const s=__all[n];s.selectedIndex=Math.floor(r*s.options.length);s.dispatchEvent(new Event('change',{bubbles:true}))}",[n,rnd.random()])
                    elif tag=='INPUT' and kind in('text','search','password','url','number'):p.evaluate("([n,v])=>{const s=__all[n];s.focus();s.value=v;s.dispatchEvent(new Event('input',{bubbles:true}));s.dispatchEvent(new Event('change',{bubbles:true}))}",[n,rnd.choice(['film','zzz','','<b>x','1234'])])
                    else:p.evaluate("n=>{__all[n]?.click()}",n)
                steps+=1;p.wait_for_timeout(rnd.choice([40,150,500]))
                if steps%6==0:
                    p.wait_for_timeout(700)
                    s=p.evaluate("""()=>({wide:document.documentElement.scrollWidth-innerWidth,hash:location.hash,empty:!document.getElementById('main').innerText.trim()&&document.getElementById('player').hidden&&!document.querySelector('dialog[open]'),toast:document.querySelector('.toast')?.innerText??'',
                      odd:(document.body.innerText.match(/.{0,30}(undefined|NaN|\\[object|null,|&amp;|\\{\\d?\\}).{0,30}/)??[''])[0],
                      cut:[...document.querySelectorAll('main button,main .tabs a,#side a,dialog button')].filter(n=>n.checkVisibility()&&n.scrollWidth>n.clientWidth+2&&getComputedStyle(n).overflowX!=='visible'&&n.innerText.trim()).slice(0,1).map(n=>n.innerText.trim().slice(0,40)).join()})""")
                    if s['wide']>1:bad(f"WIDER than the screen by {s['wide']} at {s['hash']} "+str(p.evaluate("[...document.querySelectorAll('body *')].filter(n=>n.getBoundingClientRect().right>innerWidth+2&&n.checkVisibility()).slice(0,9).map(n=>n.tagName+'#'+n.id+'.'+n.className+' '+Math.round(n.getBoundingClientRect().left)+'-'+Math.round(n.getBoundingClientRect().right))")))
                    if s['empty']:
                        p.wait_for_timeout(3500)
                        if p.evaluate("!document.getElementById('main').innerText.trim()&&document.getElementById('player').hidden&&!document.querySelector('dialog[open]')"):bad('EMPTY page at '+s['hash']);p.goto(base+'/#/');p.reload()
                    if s['odd']:bad('ODD text: '+s['odd']+' at '+s['hash'])
                    if s['cut']:bad('CUT: '+s['cut']+' at '+s['hash'])
                    if s['toast']:bad('SAYS: '+s['toast'])
                if steps%70==0:p.goto(base+'/#/');p.wait_for_timeout(300)
            except Exception as e:
                if 'context was destroyed' in str(e) or 'navigation' in str(e):p.wait_for_timeout(500);continue
                bad('CRASH '+str(e)[:200]);p.goto(base+'/#/');p.wait_for_timeout(500)
        print(f'== {KIND} {LANG or "en"}: {steps} steps, {len(found)} things')
        for n,(k,t) in enumerate(found.values(),1):print(f' {n}. {k}\n      after {t}')
finally:
    for x in runs:x.kill()
