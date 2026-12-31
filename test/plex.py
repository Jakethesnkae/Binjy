# Signing in to Plex in the desktop app: it opens in the browser, and the app goes on by itself once Mizly is approved there. Plex is played here. Needs playwright with Chromium.
import subprocess,tempfile,re,os,threading
from http.server import BaseHTTPRequestHandler,ThreadingHTTPServer
from playwright.sync_api import sync_playwright
HERE=os.path.dirname(os.path.abspath(__file__));T=tempfile.mkdtemp()
subprocess.run(['go','build','-o',T+'/mizly','.'],cwd=HERE+'/..',check=True)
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
        c.add_init_script("window.browsed=[];window.open=u=>{browsed.push(u);return null}")   # the app hands these to the browser
        g=c.new_page();approved=[False];asked=[0]
        c.route('https://plex.tv/**',lambda r:r.fulfill(json={'id':7,'code':'abcd1234'},headers={'Access-Control-Allow-Origin':'*','Access-Control-Allow-Headers':'*'}))
        def check(r):
            asked[0]+=1;r.fulfill(json={'approved':approved[0],'servers':[{'id':'s1','name':'Shed','owned':True}] if approved[0] else []})
        c.route(re.compile(r'/api/connect/plex/.+'),check)
        g.goto(at[0]);base=re.match(r'http://[^/]+',at[0])[0]
        g.goto(base+'/#/connect/plex');g.wait_for_selector('text=Open Plex again')
        ok('Plex opens in the browser, and the app stays',g.evaluate('browsed.length')==1 and g.url.startswith(base),g.url)
        to=g.evaluate('browsed[0]');ok('without a way back into the app',to.startswith('https://app.plex.tv/auth#?') and 'code=abcd1234' in to and 'forwardUrl' not in to,to)
        g.screenshot(path=os.environ.get('SHOT',T+'/wait.png'));g.click('text=Open Plex again');ok('it can be opened again',g.evaluate('browsed.length')==2)
        g.wait_for_timeout(4500);ok('it keeps asking',asked[0]>=2,asked[0]);approved[0]=True
        g.wait_for_selector('text=Shed');ok('and goes on once it is approved',True)
        approved[0]=False;g.goto(base+'/#/settings/profiles');g.wait_for_selector('text=Shed',state='detached');g.wait_for_selector('.titlebar');g.wait_for_timeout(500);g.evaluate("void startPlex({page:'settings/profiles'})");g.wait_for_selector('text=Open Plex again')
        g.click('.titlebar a');g.wait_for_selector('text=Open Plex again',state='detached');n=asked[0];g.wait_for_timeout(4500);ok('Back leads to the page that asked, and it stops asking',g.url.endswith('#/settings/profiles') and asked[0]<=n+1,asked[0]-n)
finally: M.kill()
