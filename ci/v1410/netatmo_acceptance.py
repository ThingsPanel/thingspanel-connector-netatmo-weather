"""Exercise the reviewer candidate via browser-equivalent native session and actual product APIs."""
from lab_api import *
import sys, datetime
stage=sys.argv[1]
admin,tenant=init()
state=read_private('netatmo-access-private.json')
origin='https://panel.example.invalid'
h={'Origin':origin,'Sec-Fetch-Site':'same-origin'}
base='/api/v1/service/access/netatmo/'
def request(path,body,token=tenant,extra=None):
    return api('POST',base+path,token,body,headers={**h,**(extra or {})})
def denied(path,body,token,headers=None):
    try: request(path,body,token,headers)
    except RuntimeError:return
    raise AssertionError('unauthorized path accepted')
if stage=='import':
    # Actual outer frontend blocks internal managed API even if an x-token is present.
    for path in ('/api/v1/plugin/netatmo/poll','/automation-core/api/v1/plugin/netatmo/poll'):
        req=urllib.request.Request(FRONTEND+path,data=b'{}',headers={'Content-Type':'application/json','x-token':tenant})
        try:
            OPENER.open(req,timeout=10)
        except urllib.error.HTTPError as e:
            assert e.code==404
        else:raise AssertionError('public internal runtime admitted')
    a={'access_id':state['access_id']}
    denied('status',a,admin)
    denied('status',a,tenant,{'Origin':'https://wrong.example.invalid'})
    status=request('status',a);assert status['status']=='not_connected'
    start=request('connect',a)
    u=urllib.parse.urlparse(start['authorize_url']);q=urllib.parse.parse_qs(u.query)
    assert u.scheme=='https' and u.hostname=='api.netatmo.com' and u.path=='/oauth2/authorize'
    assert q['scope']==['read_station'] and q['redirect_uri']==[origin+'/service-access/netatmo-return']
    callback={'state':q['state'][0],'code':'isolated-weather-code'}
    assert request('finish',callback)['status']=='authorized'
    first=request('discover',a);assert first['total']==1 and not first['list'][0]['is_bind']
    num=first['list'][0]['device_number'];assert num.startswith('netatmo-')
    denied('import',{**a,'device_number':'netatmo-'+'0'*32},tenant)
    imported=request('import',{**a,'device_number':num})
    assert imported['created'] and imported['device_id']
    replay=request('import',{**a,'device_number':num});assert replay['device_id']==imported['device_id'] and not replay['created']
    assert request('discover',a)['list'][0]['is_bind']
    ident=imported['device_id']
    # Optional Thing Model. Native import did not take a vendor credential or arbitrary config.
    # Existing platform telemetry accepts dynamic values; verify on original API first, no model write needed by this candidate.
    state.update(device_id=ident,device_number=num);save_private('netatmo-access-private.json',state)
    if os.environ.get('TP819_NETATMO_MODEL')=='1':
        from netatmo_model import create_and_bind
        state['config_id']=create_and_bind(tenant,ident);save_private('netatmo-access-private.json',state)
        from netatmo_template import publish_and_import
        publish_and_import(admin,tenant,state['config_id'],ident)
    print('PASS actual native login/owner authorization-code flow over isolated verified TLS, discovery/import duplicate and wrong owner/number denied')
elif stage=='readback':
    expected={'temperature_c':21.5,'humidity_pct':47,'co2_ppm':550,'pressure_hpa':1012,'noise_db':35}
    ident=state['device_id']
    for i in range(240):
        try:
            data=api('GET','/api/v1/telemetry/datas/current/'+ident,tenant)
            fields={row.get('key'):row.get('value') for row in data if row.get('ts') is not None}
            if all(fields.get(k)==v for k,v in expected.items()):break
        except RuntimeError: pass
        time.sleep(5)
    else:raise RuntimeError('actual platform telemetry timeout')
    now=int(time.time())
    for k,v in expected.items():
        rows=api('GET','/api/v1/telemetry/datas/history',tenant,query={'device_id':ident,'key':k,'start_time':now-600,'end_time':now+2})
        assert any(r.get('key')==k and r.get('value')==v for r in rows)
    status=api('GET','/api/v1/device/online/status/'+ident,tenant);assert status.get('is_online')==1
    print('PASS original authenticated MQTT broker + platform current/history/online exact five synthetic weather points')
    access={'access_id':state['access_id']}
    denied('disconnect',access,admin)
    stopped=request('disconnect',access);assert stopped['status']=='reauthorization_required'
    assert request('disconnect',access)['action']=='reconnect'
    # A consent disconnect must preserve real native device and actual stored history.
    for k,v in expected.items():
        rows=api('GET','/api/v1/telemetry/datas/history',tenant,query={'device_id':ident,'key':k,'start_time':now-600,'end_time':now+2})
        assert any(r.get('key')==k and r.get('value')==v for r in rows)
    start=request('connect',access);u=urllib.parse.urlparse(start['authorize_url']);q=urllib.parse.parse_qs(u.query)
    assert u.scheme=='https' and u.hostname=='api.netatmo.com'
    assert request('finish',{'state':q['state'][0],'code':'isolated-weather-code'})['status']=='authorized'
    assert request('discover',access)['list'][0]['is_bind']
    reconnect_at=datetime.datetime.now(datetime.timezone.utc)
    previous=request('import',{**access,'device_number':state['device_number']})
    assert previous['device_id']==ident and not previous['created']
    print('PASS actual native disconnect and explicit reconnect preserve same device plus actual MQTT history')
    if 'config_id' in state:
        assert api('GET','/api/v1/device/detail/'+ident,tenant)['device_config_id']==state['config_id']
        print('PASS actual native model association preserved through reconnect')
    # A reauthorized existing binding must eventually deliver a fresh sample
    # itself. Compare platform-owned wall-clock timestamps, not a broker ACK.
    # The 15-minute production poll budget stays unchanged.
    for i in range(240):
        try:
            data=api('GET','/api/v1/telemetry/datas/current/'+ident,tenant)
            fresh={row.get('key'):row.get('value') for row in data if row.get('ts') is not None and datetime.datetime.fromisoformat(row['ts'].replace('Z','+00:00'))>reconnect_at}
            if all(fresh.get(k)==v for k,v in expected.items()):break
        except (RuntimeError,ValueError,TypeError,AttributeError): pass
        time.sleep(5)
    else:raise RuntimeError('actual resumed telemetry timeout after native reconnect')
    now=int(time.time())
    for k,v in expected.items():
        rows=api('GET','/api/v1/telemetry/datas/history',tenant,query={'device_id':ident,'key':k,'start_time':int(reconnect_at.timestamp()),'end_time':now+2})
        # Distinguish the current fresh readback from the pre-disconnect sample.
        assert any(r.get('key')==k and r.get('value')==v for r in rows)
    print('PASS actual freshly timestamped current and history after reauthorization, unchanged production poll interval')
    api('DELETE','/api/v1/device/'+ident,tenant)
    assert not request('discover',{'access_id':state['access_id']})['list'][0]['is_bind']
    print('PASS actual native device deletion removes authorized binding')
else:raise AssertionError('unknown stage')
