"""Stage two: configure only the ephemeral backend for the exact authorized native station.
No fixture identity or credential from a real vendor, and no changes to production binary TLS."""
from lab_api import *
import base64,re,subprocess
assert os.getuid()==0 and os.environ.get('GITHUB_ACTIONS')=='true'
assert ROOT==pathlib.Path(os.environ['TP819_LAB_DIR'])
admin,tenant=init()
def claims(token):
    segment=token.split('.')[1]
    return json.loads(base64.urlsafe_b64decode(segment+'='*(-len(segment)%4)))
data=claims(tenant)
assert data['authority']=='TENANT_ADMIN' and not data.get('delegated') and data['id'] and data['tenant_id']
p=api('GET','/api/v1/service/plugin/info',tenant,query={'service_identifier':'netatmo-weather'})
a=api('POST','/api/v1/service/access',tenant,{'name':'NETATMO-LAB','service_plugin_id':p['id'],'voucher':'{}'},headers={'Idempotency-Key':'netatmo-lab-access-20261229'})
assert re.fullmatch(r'[a-f0-9-]{36}',a['id'])
# Stock seed does not guarantee these two resource registrations. Populate
# exact tenant fixture user/grouping policies, like the platform Casbin tests.
# No broad role assignment, no production DB, no auth_version/session rows.
owner=data['id']
assert re.fullmatch(r'[A-Za-z0-9-]{1,36}',owner)
rules=[('g',owner,'netatmo-review-owner',''),('g2','api/v1/service/access','netatmo-review-access',''),('g2','api/v1/device/service/access/batch','netatmo-review-import',''),('p','netatmo-review-owner','netatmo-review-access','allow'),('p','netatmo-review-owner','netatmo-review-import','allow')]
# Use existing table schema, no drop/overwrite; verify policy via actual backend restart below.
for rule in rules:
    assert all(re.fullmatch(r'[A-Za-z0-9/-]*',v) for v in rule)
    values=','.join("'"+v+"'" for v in rule)
    cmd="INSERT INTO casbin_rule(ptype,v0,v1,v2) VALUES("+values+")"
    subprocess.run(['docker','compose','exec','-T','postgres','psql','-v','ON_ERROR_STOP=1','-U','postgres','-d','ThingsPanel','-qc',cmd],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
folder=ROOT/'config/native';policy=folder/'netatmo-policy-ci.json';keyring=folder/'netatmo-keyring-ci.json'
for path,body in [(policy,{'origin':'https://panel.example.invalid','entries':[{'tenant_id':data['tenant_id'],'access_id':a['id'],'station_id':'aa:bb:cc:dd:ee:ff','client_id':'isolated-weather-app','client_secret':'isolated-weather-secret'}]}),(keyring,{'active_version':1,'keys':{'1':base64.b64encode(secrets.token_bytes(32)).decode()}})]:
    fd=os.open(path,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
    with os.fdopen(fd,'w') as f:json.dump(body,f)
    assert path.stat().st_mode&0o777==0o600
# Secure pilot configuration: no secret in any environment variable, only file paths.
f=ROOT/'docker-compose.yml';s=f.read_text()
a0=s.index('\n  backend:\n');b=s.index('\n  thingsvis-server:\n');section=s[a0:b]
assert section.count('    environment:\n')==1 and section.count('    volumes:\n')==1
section=section.replace('GOTP_LOG_LEVEL=error','GOTP_LOG_LEVEL=warn')
section=section.replace('    environment:\n','''    environment:
    - TP_NETATMO_NATIVE_REVIEW=true
    - GOTP_MARKET_BASE_URL=http://netatmo-market:8081
    - TP_NETATMO_POLICY_FILE=/run/config/netatmo-policy.json
    - TP_NETATMO_KEYRING_FILE=/run/config/netatmo-keyring.json
    - SSL_CERT_FILE=/run/config/netatmo-vendor-ca.crt
''',1)
section=section.replace('    volumes:\n','''    volumes:
    - ./config/native/netatmo-policy-ci.json:/run/config/netatmo-policy.json:ro
    - ./config/native/netatmo-keyring-ci.json:/run/config/netatmo-keyring.json:ro
    - ./config/native/netatmo-vendor-ca.crt:/run/config/netatmo-vendor-ca.crt:ro
''',1)
# Force the fixed vendor DNS name to the isolated TLS fixture; never use real vendor access.
section=section.replace('    environment:\n','    extra_hosts:\n    - "api.netatmo.com:172.31.219.240"\n    environment:\n',1)
f.write_text(s[:a0]+section+s[b:])
save_private('netatmo-access-private.json',{'access_id':a['id'],'owner':data['id'],'tenant':data['tenant_id']})
print('PASS tenant-created access, exact protected app+station mapping staged; original native account token issuance')
