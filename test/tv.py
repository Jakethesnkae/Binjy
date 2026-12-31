# A pretend TV that takes films over DLNA, for extras.py: tv.py NAME. It answers a search on the network, and really fetches the start of what it's given.
import re,socket,struct,sys,threading,time,urllib.request
from html import unescape
from http.server import BaseHTTPRequestHandler,ThreadingHTTPServer
from xml.sax.saxutils import escape
state={'now':'NO_MEDIA_PRESENT','film':'','at':0.,'since':time.time(),'loud':30}
def place(): return state['at']+(time.time()-state['since'] if state['now']=='PLAYING' else 0)
def put(at,now): state.update(at=at,now=now,since=time.time())
clock=lambda s:f'{int(s)//3600}:{int(s)//60%60:02}:{int(s)%60:02}'
class H(BaseHTTPRequestHandler):
    def log_message(s,*a):pass
    def say(s,b,kind='text/xml'):
        b=b.encode();s.send_response(200);s.send_header('Content-Type',kind);s.send_header('Content-Length',str(len(b)));s.end_headers();s.wfile.write(b)
    def do_GET(s):
        kind=lambda k,n,at:f'<service><serviceType>urn:schemas-upnp-org:service:{k}:1</serviceType><controlURL>{at}</controlURL></service>'
        s.say(f'<root xmlns="urn:schemas-upnp-org:device-1-0"><device><deviceType>urn:schemas-upnp-org:device:MediaRenderer:1</deviceType><friendlyName>{escape(sys.argv[1])}</friendlyName><UDN>uuid:pretend-tv</UDN><serviceList>{kind("AVTransport",1,"/go")}{kind("RenderingControl",1,"/sound")}</serviceList></device></root>')
    def do_POST(s):
        body=s.rfile.read(int(s.headers['Content-Length'])).decode();what=s.headers['SOAPAction'].strip('"').split('#')[1];get=lambda n:unescape(re.search(f'<{n}>(.*?)</{n}>',body,re.S)[1]);out=''
        if what=='SetAVTransportURI':
            state['film']=get('CurrentURI');put(0,'STOPPED')
            with urllib.request.urlopen(state['film']) as r: assert r.headers['Content-Type'].startswith('video/') and len(r.read(1000))==1000
        if what=='Play':put(place(),'PLAYING')
        if what=='Pause':put(place(),'PAUSED_PLAYBACK')
        if what=='Stop':put(0,'STOPPED')
        if what=='Seek':h,m,x=map(int,get('Target').split(':'));put(h*3600+m*60+x,state['now'])
        if what=='SetVolume':state['loud']=int(get('DesiredVolume'))
        if what=='GetTransportInfo':out=f"<CurrentTransportState>{state['now']}</CurrentTransportState>"
        if what=='GetPositionInfo':out=f'<TrackDuration>0:02:00</TrackDuration><RelTime>{clock(place())}</RelTime>'
        if what=='GetVolume':out=f"<CurrentVolume>{state['loud']}</CurrentVolume>"
        s.say(f'<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:{what}Response xmlns:u="x">{out}</u:{what}Response></s:Body></s:Envelope>')
web=ThreadingHTTPServer(('0.0.0.0',0),H);threading.Thread(target=web.serve_forever,daemon=True).start()
ear=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);ear.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1);ear.bind(('',1900))
ear.setsockopt(socket.IPPROTO_IP,socket.IP_ADD_MEMBERSHIP,struct.pack('4s4s',socket.inet_aton('239.255.255.250'),socket.inet_aton('0.0.0.0')))
while True:
    asked,who=ear.recvfrom(2000)
    if b'M-SEARCH' in asked and b'MediaRenderer' in asked:
        way=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);way.connect(who);mine=way.getsockname()[0];way.close()
        ear.sendto(f'HTTP/1.1 200 OK\r\nST: urn:schemas-upnp-org:device:MediaRenderer:1\r\nLOCATION: http://{mine}:{web.server_port}/tv.xml\r\n\r\n'.encode(),who)
