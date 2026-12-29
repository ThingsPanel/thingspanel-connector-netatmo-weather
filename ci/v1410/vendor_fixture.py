"""Isolated synthetic vendor. Fixed weather scope; never uses real credentials."""
import http.server,json,ssl,time,urllib.parse,pathlib
root=pathlib.Path('/fixture')
class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def response(self,status,v):
        body=json.dumps(v).encode()
        self.send_response(status);self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(body)));self.end_headers();self.wfile.write(body)
    def do_POST(self):
        if self.path!='/oauth2/token': return self.response(404,{})
        raw=self.rfile.read(min(int(self.headers.get('Content-Length','0')),8192))
        q=urllib.parse.parse_qs(raw.decode())
        # These strings are deliberately synthetic and impossible real credentials.
        expect={'grant_type':['authorization_code'],'code':['isolated-weather-code'],'client_id':['isolated-weather-app'],'client_secret':['isolated-weather-secret'],'scope':['read_station'],'redirect_uri':['https://panel.example.invalid/service-access/netatmo-return']}
        if q!=expect: return self.response(400,{'error':'fixture rejected'})
        print('token-accepted',flush=True)
        self.response(200,{'access_token':'isolated-weather-access','refresh_token':'isolated-weather-refresh','expires_in':10800,'scope':['read_station']})
    def do_GET(self):
        u=urllib.parse.urlparse(self.path)
        if u.path!='/api/getstationsdata' or urllib.parse.parse_qs(u.query).get('device_id')!=['aa:bb:cc:dd:ee:ff'] or self.headers.get('Authorization')!='Bearer isolated-weather-access':
            print('station-rejected',flush=True)
            return self.response(403,{})
        print('station-accepted',flush=True)
        self.response(200,{'status':'ok','body':{'devices':[{'_id':'aa:bb:cc:dd:ee:ff','type':'NAMain','read_only':False,'reachable':True,'dashboard_data':{'time_utc':int(time.time()),'Temperature':21.5,'Humidity':47,'CO2':550,'Pressure':1012,'Noise':35}}]}})
server=http.server.ThreadingHTTPServer(('0.0.0.0',443),Handler)
ctx=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain(root/'vendor.crt',root/'vendor.key')
server.socket=ctx.wrap_socket(server.socket,server_side=True)
server.serve_forever()
