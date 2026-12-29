"""Review-only wiring of matching native auth in a fresh runner stack.
No credentials copied, no production files modified, no policy bypass.
"""
import hashlib,json,os,pathlib,re,subprocess,sys,urllib.parse
root=pathlib.Path.cwd(); image=sys.argv[1]; project=os.environ['TP819_PROJECT']
assert re.fullmatch(r'tp819-ci-[0-9]+-[0-9]+',project) and image==project+'-encore:native-owner'
assert os.environ.get('GITHUB_ACTIONS')=='true' and os.getuid()==0 and root==pathlib.Path(os.environ['TP819_LAB_DIR'])
subprocess.run(['docker','image','inspect',image],check=True,stdout=subprocess.DEVNULL)
# All generated secrets are from the prior fresh isolated installer preparation.
values=dict(line.split('=',1) for line in (root/'.env').read_text().splitlines() if '=' in line and not line.startswith('#'))
assert re.fullmatch('[0-9a-f]{48}',values['TP_DATABASE_PASSWORD']) and re.fullmatch('[0-9a-f]{64}',values['TP_JWT_KEY'])
# Match actual shared Community Redis db=1 and auth signing key. The native
# service itself issues/verifies credentials; no session rows or token injection.
config={'databaseDriver':'postgres','databaseUrl':'postgresql://postgres:'+urllib.parse.quote(values['TP_DATABASE_PASSWORD'],safe='')+'@postgres:5432/ThingsPanel?sslmode=disable','redisUrl':'redis://:redis@redis:6379/1','signingKey':values['TP_JWT_KEY'],'sameOriginOnly':True,'sessionSeconds':3600,'maxFailures':5,'lockSeconds':900}
n=root/'config/native';p=n/'auth-owner-ci.json'
fd=os.open(p,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
with os.fdopen(fd,'w') as f:json.dump(config,f)
assert p.stat().st_mode&0o777==0o600
compose=root/'docker-compose.yml';s=compose.read_text()
# Only change the two reviewed Encore processes, not backend/Agent/broker or
# port exposure. Preserve every existing runtime business and notification setting.
for name,filename,next_name in [('encore-api','runtime.encore.json','notification-smtp'),('notification-core','runtime.notification.json','automation-scheduler')]:
 # Anchor top-level service keys; nested depends_on keys may contain the same text.
 starts=list(re.finditer(r'(?m)^  '+re.escape(name)+r':$' ,s));ends=list(re.finditer(r'(?m)^  '+re.escape(next_name)+r':$',s))
 assert len(starts)==len(ends)==1 and starts[0].start()<ends[0].start()
 a,b=starts[0].start(),ends[0].start();part=s[a:b]
 assert part.count('TP_AUTH_MODE: legacy-jwt')==1 and part.count('    volumes:\n')==1
 digest=hashlib.sha256((n/filename).read_bytes()).hexdigest()
 part,count=re.subn(r'(?m)^    image: .*$',f'    image: {image}',part);assert count==1
 part=part.replace('      TP_AUTH_MODE: legacy-jwt',f'      TP_AUTH_MODE: native\n      TP_AUTH_CONFIG_FILE: /run/config/auth-owner.json\n      TP_AUTH_PRIVACY_READY: "1"\n      TP_AUTH_INFRA_CONFIG_PATH: /run/config/runtime.json\n      TP_AUTH_INFRA_SHA256: "{digest}"\n      TP_AUTH_BASE_URL: http://encore-api:14000')
 part=part.replace('    volumes:\n','    volumes:\n    - ./config/native/auth-owner-ci.json:/run/config/auth-owner.json:ro\n',1)
 s=s[:a]+part+s[b:]
compose.write_text(s)
# Copy the exact native auth route ownership pattern from deploy/auth, with
# local Compose upstream. POST member creation belongs to the native owner;
# existing Community list/PUT calls continue via their intended existing owner.
nginx=root/'niginx.conf';s=nginx.read_text();assert s.count('http {\n')==1 and s.count('        location /api {')==1
s=s.replace('http {\n','''http {
    upstream tp_lab_auth { server encore-api:14000; }
    upstream tp_lab_community { server backend:9999; }
    map $request_method $tp_lab_account_owner {
        POST tp_lab_auth;
        default tp_lab_community;
    }
''',1)
route='''        location ^~ /automation-core/api/ { return 404; }
        location ~ ^/api/v1/(auth/.*|login|user/(detail|logout|refresh|transform|update)|board/user/update(/password)?|tenant/(setup-state|has-admin|super-admin/init|email/register)|verification/code|reset/password)$ {
            access_log off;
            proxy_pass http://tp_lab_auth;
            proxy_set_header Host $http_host;
            proxy_set_header X-Forwarded-Proto $scheme;
            proxy_set_header Authorization $http_authorization;
            proxy_set_header X-Token $http_x_token;
            add_header Cache-Control "no-store" always;
        }
        location = /api/v1/user {
            access_log off;
            proxy_pass http://$tp_lab_account_owner;
            proxy_set_header Host $http_host;
            proxy_set_header X-Forwarded-Proto $scheme;
            proxy_set_header Authorization $http_authorization;
            proxy_set_header X-Token $http_x_token;
            add_header Cache-Control "no-store" always;
        }
'''
s=s.replace('        location /api {',route+'        location /api {',1);nginx.write_text(s)
# No host ports exposed or new credentials logged. Check rendered config structurally.
x=json.loads(subprocess.check_output(['docker','compose','config','--format','json']))
for name in ('encore-api','notification-core'):
 service=x['services'][name];assert service['image']==image and service['environment']['TP_AUTH_MODE']=='native' and not service.get('ports')
 assert service['environment']['TP_AUTH_INFRA_SHA256']==hashlib.sha256((n/('runtime.encore.json' if name=='encore-api' else 'runtime.notification.json')).read_bytes()).hexdigest()
assert not x['services']['postgres'].get('ports') and not x['services']['redis'].get('ports')
print('PASS fresh private native-auth config, signed runtime digest and same-origin owner routes; no generated token')
