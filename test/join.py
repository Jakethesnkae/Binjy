# Connecting AniList through the page on app.mizly.org: the device's code, AniList (played here), and back. Needs playwright with Chromium, and npm ci in auth.
import json,os,re,subprocess,tempfile,time,urllib.request
from playwright.sync_api import sync_playwright
HERE=os.path.dirname(os.path.abspath(__file__));T=tempfile.mkdtemp();at='http://localhost:8953'
subprocess.run(['go','build','-o',T+'/mizly','./server'],cwd=HERE+'/..',check=True)
def ok(what,x,*more):
    print('ok ' if x else 'BAD',what,*more,flush=True)
    if not x:raise SystemExit(1)
def call(path,body=None):
    try:
        with urllib.request.urlopen(urllib.request.Request(at+path,data=None if body is None else json.dumps(body).encode(),headers={'Content-Type':'application/json'})) as r:return json.load(r)
    except urllib.error.HTTPError as e:return {'status':e.code,**json.load(e)}
M=subprocess.Popen([T+'/mizly'],cwd=HERE+'/..',env={**os.environ,'DATA_DIR':T+'/d','PORT':'8953','AUTH_PORT':'8954','MIZLY_PAGES':'http://127.0.0.1:9/'},stdout=subprocess.DEVNULL,stderr=subprocess.STDOUT)
try:
    for _ in range(100):
        try:urllib.request.urlopen(at+'/api/auth/options');break
        except Exception:time.sleep(.2)
    with sync_playwright() as p:
        b=p.chromium.launch(executable_path=os.environ['CHROME']) if 'CHROME' in os.environ else p.chromium.launch(channel='chrome')
        c=b.new_context(viewport={'width':412,'height':800});g=c.new_page();g.on('pageerror',lambda e:ok('no mistakes in the page',False,e));asked=[]
        def anilist(r):asked.append(r.request.url);r.fulfill(status=302,headers={'Location':at+'/connected#access_token='+'t'*900+'&token_type=Bearer&expires_in=31536000'})
        c.route('https://anilist.co/**',anilist);c.route(at+'/api/join',lambda r:r.fulfill(json={'id':'4711'}) if r.request.method=='GET' else r.continue_())
        got=call('/api/join',{});ok('a device gets a code',re.fullmatch(r'[A-Z2-7]{4}-[A-Z2-7]{4}',got['user_code']) and got['verification_uri_complete'].endswith('/join/'+got['user_code']))
        take=lambda:call('/api/join/token',{'secret':got['device_code']});ok('and nothing before someone allows it',take().get('access_token')=='')
        g.goto(at+'/join/'+got['user_code']);g.wait_for_selector('h1');ok('the page shows the same code, and warns',got['user_code'] in g.inner_text('main') and 'If someone sent you this link' in g.inner_text('main'))
        if os.environ.get('PICTURES'):g.screenshot(path=os.environ['PICTURES']+'/join.png')
        g.click('button');g.wait_for_selector('text=AniList is connected');ok('AniList is asked for the right app',asked==['https://anilist.co/api/v2/oauth/authorize?client_id=4711&response_type=token'],asked)
        ok('the sign-in is gone from the address',g.url==at+'/connected',g.url)
        k=take();ok('the device gets it, for a year',k['access_token']=='t'*900 and k['expires_in']==31536000);ok('and only once',take().get('status')==400 or take().get('status')==502,take())
        g.goto('about:blank');g.goto(at+'/connected#access_token=abc');g.wait_for_selector("text=That didn't work");ok('a link from someone else does nothing',True)
        other=call('/api/join',{})['user_code'];g.goto(at+'/join');g.fill('input',other.lower().replace('-',' '));g.click('button');g.wait_for_selector(f'text={other}');ok('a code can be typed',True)
finally:M.terminate();M.wait()
print('all good')
