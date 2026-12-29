"""Emit only fixed stage/count observations from this disposable lab, never credentials or log text."""
import json,os,pathlib,re,subprocess,sys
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
try:
    text=subprocess.check_output(['docker','logs','--tail','300',cid],text=True,stderr=subprocess.STDOUT,timeout=30)
    for event in ('managed-inventory-empty','managed-inventory-bound','managed-rejected','managed-unavailable','mqtt-connect-failed','mqtt-connected','weather-poll-denied','weather-poll-unavailable','weather-poll-succeeded','weather-publish-failed','weather-publish-confirmed'):
        show(event,len(re.findall(r'netatmo_stage='+event+r'(?![a-z-])',text)))
    show('legacy-auth-stop',text.count('reconciliation stopped: managed runtime identity rejected'))
    show('legacy-reconciliation-failure',text.count('binding reconciliation failed'))
except (subprocess.SubprocessError,OSError):
    # The official Agent may intentionally configure log driver "none".
    print('DIAG connector-logs unavailable')
# Only fixed synthetic station/access counts from the verified isolated project.
state=json.loads((root/'netatmo-access-private.json').read_text())
ident=state['device_id']
assert re.fullmatch(r'[a-f0-9-]{36}',ident)
queries={
  'native-ledger':"SELECT count(*) FROM devices WHERE id='%s' AND is_enabled='enabled' AND activate_flag='active'"%ident,
  'native-private-binding':"SELECT count(*) FROM service_access_netatmo_binding WHERE device_id='%s'"%ident,
  'native-transport-binding':"SELECT count(*) FROM broker_transport_bindings WHERE device_id='%s' AND phase='active'"%ident,
  'native-ingress-receipts':"SELECT count(*) FROM broker_ingress_receipts WHERE device_id='%s'"%ident,
  'native-ingress-telemetry':"SELECT count(*) FROM broker_ingress_receipts WHERE device_id='%s' AND stream='telemetry_sample'"%ident,
  'native-ingress-state':"SELECT count(*) FROM broker_ingress_receipts WHERE device_id='%s' AND stream='state_transition'"%ident,
  'native-history-rows':"SELECT count(*) FROM telemetry_datas WHERE device_id='%s'"%ident,
  'native-telemetry-activity':"SELECT count(*) FROM broker_telemetry_activity WHERE device_id='%s'"%ident,
  'native-ingress-pending':"SELECT count(*) FROM broker_ingress_receipts WHERE device_id='%s' AND state='pending'"%ident,
  'native-ingress-fenced':"SELECT count(*) FROM broker_ingress_receipts WHERE device_id='%s' AND state='fenced'"%ident,
  'native-ingress-quarantine':"SELECT count(*) FROM broker_ingress_quarantine WHERE device_id='%s'"%ident,
  'native-plugin-context':"SELECT count(*) FROM broker_plugin_contexts WHERE principal_json->>'device_id'='%s'"%ident,
  'native-telemetry-rows':"SELECT count(*) FROM telemetry_current_datas WHERE device_id='%s'"%ident,
  'enabled-managed-installation':"SELECT count(*) FROM plugin_installations WHERE plugin_id='netatmo-weather' AND state='enabled' AND desired='enabled' AND health='ok'",
  'live-managed-identity':"SELECT count(*) FROM plugin_runtime_identities WHERE plugin_instance='netatmo-weather' AND revoked_at IS NULL AND expires_at>clock_timestamp()",
}
for name,sql in queries.items():
    try:
        val=run('docker','compose','exec','-T','postgres','psql','-U','postgres','-d','ThingsPanel','-Atqc',sql).strip()
        if val.isdigit():show(name,int(val))
    except subprocess.SubprocessError: print('DIAG',name,'unavailable')
# Before the isolated connection probe, inspect fixed counters from the actual
# running process over its private loopback listener (no data or identifiers).
try:
    result=run('docker','exec',cid,'/app','--review-read-stages')
    for line in result.splitlines():
        match=re.fullmatch(r'DIAG (active-(?:inventory-bound|inventory-cleared|poll-started|poll-denied|poll-unavailable|poll-succeeded|poll-discarded|publish-failed|publish-confirmed|status-confirmed)) ([0-9]{1,6})',line)
        if match:show(match[1],int(match[2]))
except (subprocess.SubprocessError,OSError): print('DIAG active-stages unavailable')
# Read-only managed inventory from the identical Agent-created container and
# actual injected credential. No extra credential, vendor call or production
# endpoint. The response is captured privately and only fixed counters emitted.
try:
    result=subprocess.run(['docker','exec','-e','NETATMO_ISOLATED_DIAGNOSTIC=true',cid,'/app','--review-diagnose-bindings'],text=True,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=30)
    for line in result.stdout.splitlines():
        m=re.fullmatch(r'DIAG (runtime-list-(?:status|count|auth|response)|runtime-list-exact-device|runtime-mqtt-connect) ([0-9]{1,6})',line)
        if m:show(m[1],int(m[2]))
    if result.returncode != 0:print('DIAG runtime-list unavailable')
except (subprocess.SubprocessError,OSError):
    print('DIAG runtime-list unavailable')
# Synthetic vendor reports only fixed request class, not URLs, headers or values.
try:
    v=run('docker','logs','--tail','300',project+'-simulator')
    for event in ('token-accepted','station-accepted','station-rejected'):
        show('synthetic-vendor-'+event,v.splitlines().count(event))
except (subprocess.SubprocessError,OSError):print('DIAG synthetic-vendor-logs unavailable')

# Actual backend connection/storage logs are classified locally. Never print any
# original line, topic, SQL parameters, user/device ID, payload or token.
try:
    logs=run('docker','compose','logs','--no-color','--tail','3000','backend')
    scoped=[line for line in logs.splitlines() if ident in line]
    for key,pattern in {
      'backend-ingress-unacknowledged':r'Trusted MQTT delivery pending; not acknowledged',
      'backend-trusted-write-failure':r'trusted telemetry batch failed|trusted telemetry outcome unknown',
      'backend-processor-failure':r'Processor decode failed|Processor execution failed',
      'backend-cache-failure':r'Failed to get device from cache|Failed to get device from DB',
      'backend-subscription-failure':r'MQTT subscription failed|failed to subscribe MQTT Adapter topics',
      'backend-invalid-trusted':r'Invalid trusted telemetry|Trusted telemetry identity|Trusted telemetry tenant',
      'backend-sql-undefined-column':r'SQLSTATE 42703|column [^ ]+ does not exist',
      'backend-sql-constraint':r'SQLSTATE 23[0-9]{3}',
      'backend-telemetry-winner':r'telemetry (current|history) winner missing|telemetry current (does not include|value differs)',
    }.items():
        show(key,len(re.findall(pattern,logs,re.I)))
        show(key+'-scoped',sum(bool(re.search(pattern,line,re.I)) for line in scoped))
except (subprocess.SubprocessError,OSError): print('DIAG backend-classification unavailable')
