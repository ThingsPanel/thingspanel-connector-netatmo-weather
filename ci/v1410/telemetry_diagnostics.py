"""Emit only fixed stage/count observations from this disposable lab, never credentials or log text."""
import json,os,pathlib,re,subprocess,sys,urllib.request,urllib.error
assert os.getuid()==0 and os.environ.get('GITHUB_ACTIONS')=='true'
project=os.environ['TP819_PROJECT']
assert re.fullmatch(r'tp819-ci-[0-9]+-[0-9]+',project)
root=pathlib.Path(os.environ['TP819_LAB_DIR'])
assert root==pathlib.Path.cwd()
def run(*args):
    return subprocess.check_output(args,text=True,stderr=subprocess.DEVNULL,timeout=30)
def show(name,count):
    if isinstance(count,int) and 0<=count<=1000000:
        print('DIAG',name,count)
ledger=json.loads(run('docker','exec','tp-agent-'+project,'cat','/run/agent/state/state.json.activation'))
cid=ledger['instances']['netatmo-weather']['container_id']
assert re.fullmatch(r'[0-9a-f]{64}',cid)
ins=json.loads(run('docker','inspect','--format','{{json .}}',cid))
env=dict(s.split('=',1) for s in ins['Config']['Env'] if '=' in s)
for name,ok in {
    'connector-managed-flag':env.get('NETATMO_NATIVE_BROKER_REVIEW')=='true',
    'connector-service-id':env.get('TP_PLUGIN_SERVICE_IDENTIFIER', env.get('CONNECTOR_SERVICE_IDENTIFIER'))=='netatmo-weather',
    'connector-runtime-credential-injected':bool(env.get('TP_PLUGIN_RUNTIME_TOKEN') or env.get('TP_PLUGIN_RUNTIME_TOKEN_FILE')),
    'connector-backend-route':env.get('THINGSPANEL_BACKEND_URL')=='http://backend:9999',
    'connector-mqtt-route':env.get('TP_MQTT_BROKER')=='tcp://mosquitto:1883',
    'connector-running':ins['State']['Running'] is True,
}.items(): show(name,int(ok))
text=subprocess.check_output(['docker','logs','--tail','300',cid],text=True,stderr=subprocess.STDOUT,timeout=30)
for event in ('managed-inventory-empty','managed-inventory-bound','managed-rejected','managed-unavailable','mqtt-connect-failed','mqtt-connected','weather-poll-denied','weather-poll-unavailable','weather-poll-succeeded','weather-publish-failed','weather-publish-confirmed'):
    show(event,len(re.findall(r'netatmo_stage='+event+r'(?![a-z-])',text)))
show('legacy-auth-stop',text.count('reconciliation stopped: managed runtime identity rejected'))
show('legacy-reconciliation-failure',text.count('binding reconciliation failed'))
# Only fixed synthetic station/access counts from the verified isolated project.
state=json.loads((root/'netatmo-access-private.json').read_text())
ident=state['device_id']
assert re.fullmatch(r'[a-f0-9-]{36}',ident)
queries={
  'native-ledger':"SELECT count(*) FROM devices WHERE id='%s' AND is_enabled='enabled' AND activate_flag='active'"%ident,
  'native-private-binding':"SELECT count(*) FROM service_access_netatmo_binding WHERE device_id='%s'"%ident,
  'native-telemetry-rows':"SELECT count(*) FROM telemetry_current_datas WHERE device_id='%s'"%ident,
  'enabled-managed-installation':"SELECT count(*) FROM plugin_installations WHERE plugin_id='netatmo-weather' AND state='enabled' AND desired='enabled' AND health='ok'",
  'live-managed-identity':"SELECT count(*) FROM plugin_runtime_identities WHERE plugin_instance='netatmo-weather' AND revoked_at IS NULL AND expires_at>clock_timestamp()",
}
for name,sql in queries.items():
    try:
        val=run('docker','compose','exec','-T','postgres','psql','-U','postgres','-d','ThingsPanel','-Atqc',sql).strip()
        if val.isdigit():show(name,int(val))
    except subprocess.SubprocessError: print('DIAG',name,'unavailable')
# One read-only lookup using the Agent's actual auth, not a separate or invented
# token. This probes only the internal binding endpoint and does not call the
# vendor or emit the credential, body, hostname, or device identifier.
try:
    token=env.get('TP_PLUGIN_RUNTIME_TOKEN','')
    if not token and re.fullmatch(r'/[a-zA-Z0-9_./-]{1,200}',env.get('TP_PLUGIN_RUNTIME_TOKEN_FILE','')):
        token=run('docker','exec',cid,'cat',env['TP_PLUGIN_RUNTIME_TOKEN_FILE']).strip()
    if re.fullmatch(r'pri_[a-f0-9]{16}\.[a-f0-9]{48}',token):
        backend=run('docker','compose','ps','-q','backend').strip()
        assert re.fullmatch(r'[a-f0-9]{64}',backend)
        b=json.loads(run('docker','inspect','--format','{{json .}}',backend))
        ip=b['NetworkSettings']['Networks'][project+'_thingspanel_network']['IPAddress']
        assert re.fullmatch(r'172\.31\.219\.[0-9]{1,3}',ip)
        req=urllib.request.Request('http://'+ip+':9999/api/v1/plugin/netatmo/bindings',data=b'{}',method='POST',headers={'Authorization':'Bearer '+token,'Content-Type':'application/json'})
        class NoRedirect(urllib.request.HTTPRedirectHandler):
            def redirect_request(self,*args):return None
        op=urllib.request.build_opener(urllib.request.ProxyHandler({}),NoRedirect())
        try:
            with op.open(req,timeout=15) as response:
                raw=response.read(262145)
                assert len(raw)<=262144 and response.status==200
                rows=json.loads(raw)['data']
                show('runtime-list-status',response.status)
                show('runtime-list-count',len(rows))
                show('runtime-list-exact-device',sum(isinstance(x,dict) and x.get('device_id')==ident for x in rows))
        except urllib.error.HTTPError as error:show('runtime-list-status',error.code)
    else: print('DIAG runtime-list unavailable')
except Exception: print('DIAG runtime-list unavailable')
# Synthetic vendor reports only fixed request class, not URLs, headers or values.
v=run('docker','logs','--tail','300',project+'-simulator')
for event in ('token-accepted','station-accepted','station-rejected'):
    show('synthetic-vendor-'+event,v.splitlines().count(event))
