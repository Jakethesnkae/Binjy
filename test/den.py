# A small Jellyfin with made-up films, for party.py and extras.py: den.py PORT NAME SECONDS FILMS FILE [TILE]
# PIECES names a folder with the film in pieces, one folder for each soundtrack, for whoever wants it small.
# With TILE, a picture of 5 by 5 smaller ones, it has pictures for every 2 seconds. Sonarr answers on it too.
import os,sys,json,re,time
from http.server import BaseHTTPRequestHandler,ThreadingHTTPServer
from urllib.parse import urlparse,parse_qs
PIECES=os.environ.get('PIECES','')
P,N,L,HAS=int(sys.argv[1]),sys.argv[2],float(sys.argv[3]),sys.argv[4].split(',')
D=open(sys.argv[5],'rb').read();TILE=open(sys.argv[6],'rb').read() if len(sys.argv)>6 else b''
ms=[{"Id":"s","Container":"mp4","SupportsDirectPlay":True,"SupportsDirectStream":True,"MediaStreams":[{"Type":"Video","Codec":"h264","Width":640,"Height":360,"Index":0},{"Type":"Audio","Codec":"aac","Index":1,"Language":"eng","DisplayTitle":"English"},{"Type":"Audio","Codec":"aac","Index":2,"Language":"fre","DisplayTitle":"French"},{"Type":"Subtitle","Codec":"subrip","Index":3,"Language":"spa","DisplayTitle":"Spanish"}]}]
def it(id,t,name,**k): return {"Id":N[0]+id,"Type":t,"Name":name,"RunTimeTicks":int(L*1e7),"UserData":{},"MediaSources":ms,**k}
films=[it("f1","Movie","Harbor Lights",People=[{"Name":"Ann Lee","Role":"Keeper","Id":"p1","Type":"Actor"}],ProductionYear=2021,ProviderIds={"Tmdb":"101"},OfficialRating="PG",CommunityRating=7.94,CriticRating=91,LocalTrailerCount=1,Trickplay={"s":{"320":{"Width":320,"Height":180,"TileWidth":5,"TileHeight":5,"ThumbnailCount":int(L/2),"Interval":2000}}} if TILE else {}),it("f2","Movie","Paper Moons",ProductionYear=2022,ProviderIds={"Tmdb":"102"},OfficialRating="R",RemoteTrailers=[{"Url":"https://www.youtube.com/watch?v=abcdefghijk"}])]
films=[f for f in films if f["Id"][1:] in HAS]
trailer=it("trailer","Trailer","Harbor Lights Trailer")
show=it("show","Series","Lantern Street",ProductionYear=2023,ProviderIds={"Tvdb":"900"})
eps=[it(f"e{n}","Episode",f"Part {n}",SeriesName="Lantern Street",SeriesId=N[0]+"show",SeasonId=N[0]+"s1",ParentIndexNumber=1,IndexNumber=n) for n in(1,2,3)]
class H(BaseHTTPRequestHandler):
    protocol_version='HTTP/1.1'
    def log_message(s,*a):pass
    def j(s,d,c=200):
        b=json.dumps(d).encode();s.send_response(c);s.send_header('Content-Type','application/json');s.send_header('Access-Control-Allow-Origin','*');s.send_header('Content-Length',str(len(b)));s.end_headers();s.wfile.write(b)
    def do_GET(s):
        u=urlparse(s.path);q={k.lower():v[0] for k,v in parse_qs(u.query).items()};p=u.path;n=int(s.headers.get('Content-Length') or 0);s.body=s.rfile.read(n)
        if p.endswith('/stream') or p.endswith('/Download'):
            r=re.match(r'bytes=(\d+)-(\d*)',s.headers.get('Range') or '');a=int(r[1]) if r else 0;b=min(int(r[2]) if r and r[2] else len(D)-1,len(D)-1)
            s.send_response(206 if r else 200);s.send_header('Content-Type','video/mp4');s.send_header('Access-Control-Allow-Origin','*');s.send_header('Accept-Ranges','bytes');s.send_header('Content-Length',str(b-a+1))
            if r:s.send_header('Content-Range',f'bytes {a}-{b}/{len(D)}')
            s.end_headers()
            try:s.wfile.write(D[a:b+1])
            except Exception:pass
            return
        if p=='/System/Info/Public':return s.j({"ServerName":N,"Version":"10.11","Id":(N[0].lower()*32),"ProductName":"Jellyfin Server"})
        if p.endswith('AuthenticateByName'):return s.j({"AccessToken":"tok","User":{"Id":"u1","Name":"x"}})
        if p=='/UserViews':return s.j({"Items":[{"Name":"Movies","Id":"m","CollectionType":"movies"},{"Name":"Shows","Id":"t","CollectionType":"tvshows"}]})
        if '/Trickplay/320/' in p and TILE:
            s.send_response(200);s.send_header('Content-Type','image/jpeg');s.send_header('Content-Length',str(len(TILE)));s.end_headers();s.wfile.write(TILE);return
        if p.endswith('/LocalTrailers'):return s.j([trailer])
        if p.endswith('/SpecialFeatures'):return s.j([{**trailer,"Id":N[0]+"extra","Name":"The pier at night","Type":"Video","ExtraType":"DeletedScene"}] if 'f1' in p else [])
        if p=='/Users/Public':return s.j([{"Name":"Ann","HasPassword":True},{"Name":"Den kids","HasPassword":False}])
        if p=='/ping':return s.j({"status":"OK"})
        if p.startswith('/api/v3/'):
            if s.headers.get('X-Api-Key')!='key':return s.j({},401)
            if p.endswith('/status'):return s.j({"appName":"Sonarr"})
            now=time.time();at=lambda d:time.strftime('%Y-%m-%dT%H:%M:%SZ',time.gmtime(now+d*86400))
            return s.j([{"title":f"Part {n}","seasonNumber":1,"episodeNumber":n,"airDateUtc":at(d),"hasFile":d==0,"series":{"title":"Lantern Street","tvdbId":900,"images":[]}} for n,d in((4,0),(5,1),(6,9))])
        if '/Images/' in p:return s.j({},404)
        if p.endswith('/Episodes'):return s.j({"Items":eps})
        if p.endswith('PlaybackInfo'):
            w=json.loads(s.body or b'{}')
            if PIECES and w.get('MaxStreamingBitrate',1e9)<1e6:return s.j({"PlaySessionId":"x","MediaSources":[{**ms[0],"SupportsDirectPlay":False,"SupportsDirectStream":False,"TranscodingUrl":f"/videos/ears/{w.get('AudioStreamIndex') or 1}/main.m3u8?a=1"}]})
            return s.j({"PlaySessionId":"x","MediaSources":ms})
        if p.startswith('/videos/ears/') and PIECES:
            f=os.path.join(PIECES,*p.split('/')[3:5])
            if not os.path.isfile(f):return s.j({},404)
            b=open(f,'rb').read();s.send_response(200);s.send_header('Content-Type','application/vnd.apple.mpegurl' if f.endswith('m3u8') else 'video/mp2t');s.send_header('Content-Length',str(len(b)));s.end_headers();s.wfile.write(b);return
        if p.endswith('/Subtitles/3/0/Stream.srt'):
            b='1\n00:00:00,000 --> 00:01:50,000\nDejé la luz encendida para ti.\n'.encode();s.send_response(200);s.send_header('Content-Type','text/plain');s.send_header('Content-Length',str(len(b)));s.end_headers();s.wfile.write(b);return
        if p.endswith('/Similar'):return s.j({"Items":[i for i in films+[show] if i["Id"] not in p]})
        if p=='/Playlists/list/Items':return s.j({"Items":films+eps[:1]})
        if p=='/QuickConnect/Initiate':H.codes=0;return s.j({"Secret":"s3","Code":"482913"})
        if p=='/QuickConnect/Connect':H.codes+=1;return s.j({"Authenticated":H.codes>1})
        if p.endswith('AuthenticateWithQuickConnect'):return s.j({"AccessToken":"tok2","User":{"Id":"u2","Name":"y"}})
        if p=='/Items' and q.get('includeitemtypes') in('BoxSet','Playlist'):return s.j({"Items":[{"Id":"set","Name":"Harbor Saga","ChildCount":2}] if q['includeitemtypes']=='BoxSet' else [{"Id":"list","Name":"Friday night","MediaType":"Video","ChildCount":3}]})
        if p=='/Items' and (q.get('person')=='Ann Lee' or q.get('parentid')=='set'):return s.j({"Items":films+[show]})
        if p=='/Items':
            if 'ids' in q:return s.j({"Items":[i for i in films+[show,trailer,{**trailer,"Id":N[0]+"extra"}]+eps if i["Id"] in q['ids'].split(",")]})
            w=q.get('searchterm','').lower();a=films+[show]
            if q.get('parentid')=='m':a=films
            if q.get('parentid')=='t':a=[show]
            return s.j({"Items":[i for i in a if w in i["Name"].lower()] if not int(q.get('startindex','0')) else []})
        s.j({"Items":[]})
    do_POST=do_DELETE=do_GET
ThreadingHTTPServer(('127.0.0.1',P),H).serve_forever()
