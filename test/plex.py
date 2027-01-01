# Connecting to Plex: Mizly shows a short code, and goes on by itself once it's approved on Plex's site. Plex is played here. Needs playwright with Chromium.
import subprocess,tempfile,re,os,threading
from http.server import BaseHTTPRequestHandler,ThreadingHTTPServer
from playwright.sync_api import sync_playwright
HERE=os.path.dirname(os.path.abspath(__file__));T=tempfile.mkdtemp()
subprocess.run(['go','build','-o',T+'/mizly','./server'],cwd=HERE+'/..',check=True)
def ok(what,x,*more):
    print('ok ' if x else 'BAD',what,*more,flush=True)
    if not x: raise SystemExit(1)
M=subprocess.Popen([T+'/mizly'],env={**os.environ,'MIZLY_LOCAL':'1','DATA_DIR':T+'/d','MIZLY_KEY':'k'*32},stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True)   # it stops when this closes
try:
    for line in M.stdout:
        at=re.search(r'http://127\.0\.0\.1:\d+/\S*',line)
        if at: break
    ok('Mizly is up',at)
    threading.Thread(target=M.stdout.read,daemon=True).start()
    with sync_playwright() as p:
        b=p.chromium.launch(executable_path=os.environ['CHROME']) if 'CHROME' in os.environ else p.chromium.launch(channel='chrome');c=b.new_context(user_agent='Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/150.0.0.0 Safari/537.36 MizlyDesktop/0.9.1')
        g=c.new_page();approved=[False];asked=[0]
        c.route('https://plex.tv/**',lambda r:r.fulfill(json={'id':8,'code':'longcode123'} if 'strong' in r.request.url else {'id':7,'code':'abcd'},headers={'Access-Control-Allow-Origin':'*','Access-Control-Allow-Headers':'*'}))
        def check(r):
            asked[0]+=1;r.fulfill(json={'approved':approved[0],'servers':[{'id':'s1','name':'Shed','owned':True}] if approved[0] else []})
        c.route(re.compile(r'/api/connect/plex/.+'),check)
        g.goto(at[0]);base=re.match(r'http://[^/]+',at[0])[0]
        # An app opens Plex in the browser, and stays itself: for a page, an answer without anything in it is the same
        went=[];c.route('https://app.plex.tv/**',lambda r:(went.append(r.request.url),r.fulfill(status=204)))
        g.on('request',lambda r:went.append(r.url) if r.url.startswith('https://app.plex.tv/') and r.url not in went else None)
        g.goto(base+'/#/connect/plex');g.wait_for_selector("text=Sign in on Plex's page");g.wait_for_timeout(700);g.screenshot(path=os.environ.get('SHOT',T+'/wait.png'))
        ok('Plex opens at once, and the app stays',len(went)>0 and g.url.startswith(base) and g.locator('.code').count()==0,went[:1]);opened=g.get_attribute('a:has-text("Open Plex again")','href')
        ok('with the code already in it',opened.startswith('https://app.plex.tv/auth#?clientID=mizly-') and 'code=longcode123' in opened and 'forwardUrl' not in opened,opened)
        g.click('text=Use a code instead');g.wait_for_selector('text=ABCD');ok('letters for whoever wants them',True)
        with c.expect_page() as other:g.click('text=Open plex.tv/link')
        ok('and the page for the letters too',other.value.url=='https://plex.tv/link',other.value.url)
        g.wait_for_timeout(4500);ok('it keeps asking',asked[0]>=2,asked[0]);approved[0]=True
        g.wait_for_selector('text=Shed');ok('and goes on once it is approved',True)
        approved[0]=False;g.goto(base+'/#/settings/profiles');g.wait_for_selector('text=Shed',state='detached');g.wait_for_selector('.titlebar');g.wait_for_timeout(500);g.evaluate("void startPlex({page:'settings/profiles'})");g.wait_for_selector('text=Open Plex again')
        g.click('.titlebar a');g.wait_for_selector('text=Open Plex again',state='detached');n=asked[0];g.wait_for_timeout(4500);ok('Back leads to the page that asked, and it stops asking',g.url.endswith('#/settings/profiles') and asked[0]<=n+1,asked[0]-n)
        # A TV has no browser, so it shows the letters at once
        s=b.new_context(user_agent='Mozilla/5.0 (Linux; Android 14; TV) Chrome/150.0.0.0 MizlyApp/0.14.0+exo+out TV');tv=s.new_page();s.route('https://plex.tv/**',lambda r:r.fulfill(json={'id':8,'code':'longcode123'} if 'strong' in r.request.url else {'id':7,'code':'abcd'},headers={'Access-Control-Allow-Origin':'*','Access-Control-Allow-Headers':'*'}))
        tv.goto(at[0]);tv.goto(base+'/#/connect/plex');tv.wait_for_selector('text=ABCD');ok('a TV shows the letters',tv.url.startswith(base));s.close()
        # A browser goes there and back in the same window
        s=b.new_context();w=s.new_page();s.route('https://plex.tv/**',lambda r:r.fulfill(json={'id':8,'code':'longcode123'},headers={'Access-Control-Allow-Origin':'*','Access-Control-Allow-Headers':'*'}));s.route('https://app.plex.tv/**',lambda r:r.fulfill(content_type='text/html',body='<button onclick="location.href=new URLSearchParams(location.hash.slice(2)).get(\'forwardUrl\')">Allow</button>'));s.route(re.compile(r'/api/connect/plex/.+'),check);approved[0]=True
        w.goto(at[0]);w.goto(base+'/#/connect/plex');w.click('text=Allow');w.wait_for_selector('text=Shed');ok('a browser goes to Plex and comes back by itself',w.url.startswith(base))
        approved[0]=False;w.goto(base+'/#/');w.goto(base+'/#/connect/plex');w.wait_for_selector('text=Allow');w.go_back();w.wait_for_timeout(1500);ok('and Back doesn\'t send them there again',w.url.startswith(base),w.url)
finally: M.kill()
