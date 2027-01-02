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
        b=getattr(w,B).launch(**({'executable_path':os.environ['CHROME']} if B=='chromium' else {}));c=b.new_context(viewport=dict(zip(('width','height'),SIZE)),**({'user_agent':UA} if KIND=='tv' else {}),**({'has_touch':True,'is_mobile':True} if KIND=='phone' and B!='firefox' else {}));p=c.new_page();p.set_default_timeout(25000);last=['start'];trail=[]
        def bad(what):
            k=re.sub(r'\d+','N',what)[:150]
            if k not in found:
                found[k]=(what[:400],list(trail[-5:]));p.screenshot(path=f'/tmp/pics/m-{B}-{KIND}-{SEED}-{len(found)}.png')
        p.on('pageerror',lambda e:bad('ERROR '+str(e)+' '+str(getattr(e,'stack',''))[:200]));p.on('console',lambda m:m.type=='error' and not re.search(r'Failed to load resource|ERR_|blocked|CORS|NetworkError|WebSocket|establish',m.text) and bad('CONSOLE '+m.text[:300]));p.on('dialog',lambda d:d.dismiss());c.on('page',lambda q:q!=p and q.close())
        p.goto(at);p.click('text=Jellyfin');p.wait_for_selector('main form');[p.fill(f'main form input >> nth={n}',v) for n,v in enumerate([f'127.0.0.1:{PORT}','x','pw'])];p.click('main form button.main');p.click('text=Use the default settings');p.wait_for_selector('section .row .card');base=re.match(r'https?://[^/]+',p.url)[0]
        if LANG or KIND=='top':p.evaluate(f"usePrefs({{welcomed:true{',lang:%r'%LANG if LANG else ''}{',nav:%r'%'top' if KIND=='top' else ''}}}),0");p.wait_for_timeout(700);p.reload();p.wait_for_selector('section .row .card')
        PICK="""()=>{const top=[...document.querySelectorAll('dialog[open]')].at(-1)??(document.getElementById('player').hidden?document:document.getElementById('player'));const all=[...top.querySelectorAll('a[href],button,select,input')].filter(n=>{if(n.disabled||!n.checkVisibility({opacityProperty:true,visibilityProperty:true}))return false;const r=n.getBoundingClientRect();return r.width>2&&r.height>2&&r.bottom>0&&r.top<innerHeight&&r.left<innerWidth&&r.right>0&&!/^https?:|mizly:/.test(n.getAttribute('href')??'')});window.__all=all;return all.map(n=>(n.ariaLabel||n.innerText||n.placeholder||n.tagName).trim().slice(0,40)+'|'+n.tagName+'|'+(n.type||''))}"""

        LONG="A keeper finds a boat with nobody on it, and the light goes out on the one night that it may not. "*6
        LOOK="[document.documentElement.scrollWidth-innerWidth,[...document.querySelectorAll('body *')].filter(n=>n.getBoundingClientRect().right>innerWidth+2&&n.checkVisibility()).slice(0,6).map(n=>n.tagName+'.'+n.className+' '+Math.round(n.getBoundingClientRect().left)+'-'+Math.round(n.getBoundingClientRect().right))]"
        for wide,high in((360,740),(390,844),(820,1100),(1024,768),(1280,720)):
            p.set_viewport_size({'width':wide,'height':high})
            p.goto(base+'/#/');p.reload();p.wait_for_selector('section .row .card');p.wait_for_timeout(300)
            p.evaluate("""long=>{const acts=()=>el('div',{className:'acts'},el('button',{className:'main'},icon('play'),'Start'),el('button',{},icon('link'),'Copy link'),el('a',{className:'plain',href:'#/'},'Choose something else'),el('button',{},'Leave'));document.body.dataset.page='party'
              show(el('section',{className:'hero lobby'},el('div',{className:'words'},el('h1',{},'Harbor Lights'),el('p',{className:'about'},long),el('p',{className:'code'},'K7M-Q2X'),acts())))}""",LONG);p.wait_for_timeout(200);print('LAY room',wide,p.evaluate(LOOK))
            p.evaluate("location.hash=home.rows[0].items[0].id?'#/item/'+home.rows[0].items[0].server+'/'+home.rows[0].items[0].id:''");p.wait_for_selector('.hero .labels');p.wait_for_timeout(500)
            p.evaluate("long=>{let a=document.querySelector('.hero .about');if(!a){a=el('p',{className:'about'});document.querySelector('.hero .words').append(a)}a.textContent=long}",LONG);p.wait_for_timeout(200);print('LAY title',wide,p.evaluate(LOOK))
            p.evaluate("location.hash='#/settings/services'");p.wait_for_timeout(900)
            p.evaluate("""()=>{const at=document.querySelector('.sections')?.nextElementSibling??main;at.replaceChildren(el('div',{className:'lobby typed scan'},qrCode('https://simkl.com/pin?user_code=0Q8B-3QTM'),el('div',{},el('p',{},'Scan this with your phone, or open the address on any device and enter the code'),el('p',{className:'code'},'0Q8B-3QTM'),el('p',{className:'waits'},'Waiting for you to approve it'))))}""");p.wait_for_timeout(200);print('LAY code',wide,p.evaluate(LOOK),p.evaluate("(()=>{const q=document.querySelector('.scan .qr').getBoundingClientRect(),c=document.querySelector('.scan .code').getBoundingClientRect();return [c.left>q.right?'beside':'below',Math.round(c.width),document.querySelector('.scan').parentElement.className]})()"))
            if wide in(390,820,1280):p.screenshot(path=f'/tmp/lay-{wide}.png')
finally:
    for x in runs:x.kill()
