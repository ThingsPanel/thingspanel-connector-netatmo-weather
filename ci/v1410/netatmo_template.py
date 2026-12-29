"""Exercise actual local template publishing/import with an isolated marketplace fixture.
No provider account credentials or station binding may be exported.
"""
import json, os, pathlib, re, secrets
from lab_api import api, ROOT, OPENER

def publish_and_import(admin, tenant, config_id, device_id):
    assert os.getuid()==0 and os.environ.get('GITHUB_ACTIONS')=='true'
    assert ROOT==pathlib.Path.cwd() and os.environ.get('TP819_NETATMO_MODEL')=='1'
    def request(method,path,token,body=None):
        return api(method,path,token,body,headers={'Authorization':'Bearer '+token})
    def fields(model):
        return {p['identifier']:(p['kind'],p['valueType'],p['access'],p.get('unit','')) for p in model['fields']}
    doc=json.loads((pathlib.Path(__file__).resolve().parents[2]/'docs/netatmo-namain/native-create-draft.json').read_text())
    source=request('GET','/api/v1/device_config/'+config_id,tenant)
    mid=source['native_thing_model_id']
    actual=request('GET',f'/api/v2/thing-models/{mid}/versions/{source["native_thing_model_revision"]}',tenant)
    assert fields(actual['model'])==fields(doc['model'])
    assert request('GET','/api/v1/device/detail/'+device_id,tenant)['device_config_id']==config_id
    payload={'device_config_id':config_id,'market_token':'fixture-local-only','market_name':doc['model']['name'],'brand':'Netatmo','model':'NAMain','category':'default','version':'1.0.0','author':'ThingsPanel','description':'Netatmo NAMain 室内气象观测模型，仅限经所有者授权的设备。隔离测试，未进行厂商实机验收。'}
    result=request('POST','/api/v1/device/template/market/publish',tenant,payload)
    ident=result.get('id') or result.get('data',{}).get('id')
    assert re.fullmatch(r'[a-f0-9-]{36}',ident)
    with OPENER.open('http://127.0.0.1:58189/fixture/request/'+ident,timeout=15) as body:
        captured=json.load(body)['data']
    # Exact actual model snapshot and dependency, not invented hashes.
    assert set(captured)<=set('native_cover_url cover_url source_template_id name brand model category author version description device_config template_definition plugin_dependencies'.split())
    definition=captured['template_definition']
    assert set(definition)=={'native_thing_model','native_thing_model_encoding'} and definition['native_thing_model_encoding']=='raw-json-string-v1'
    dep=json.loads(definition['native_thing_model'])
    assert set(dep)<=set('contract_version source_model_id source_snapshot_id source_revision source_resources_revision source_checksum dependency_checksum model resources assets'.split())
    assert dep['source_model_id']==mid and dep['source_snapshot_id']==actual['snapshotID'] and dep['source_checksum']==actual['checksum'] and captured['source_template_id']==config_id
    assert re.fullmatch(r'[a-f0-9]{64}',dep['dependency_checksum'])
    assert fields(dep['model'])==fields(doc['model']) and not dep.get('assets')
    cfg=captured['device_config']
    assert set(cfg)<=set('name device_type protocol_type voucher_type protocol_config device_conn_type other_config additional_info auto_register image_url'.split())
    assert cfg['protocol_type']=='netatmo-weather' and cfg['device_conn_type']=='B' and cfg['voucher_type']=='ACCESSTOKEN'
    # The template should carry no provider or site configuration at all.
    assert all(cfg.get(k) in ({},None) for k in ('protocol_config','other_config','additional_info'))
    assert captured['plugin_dependencies']==[{'plugin_name':'netatmo-weather','plugin_type':'protocol','min_version':'1.0.0','required':True}]
    raw=json.dumps(captured,ensure_ascii=False,indent=2)
    for forbidden in ('isolated-weather-secret','isolated-weather-code','isolated-weather-app','fixture-local-only','aa:bb:cc:dd:ee:ff',device_id,'access_token','refresh_token','client_secret','market_token','station_id','tenant_id'):
        assert forbidden not in raw.lower(), 'portable template unexpectedly includes prohibited context'
    # Independent tenant has no Netatmo enrollment. Import is not authorization.
    email='netatmo-template-'+secrets.token_hex(6)+'@example.invalid'
    pw='Aa9!'+secrets.token_hex(20)
    api('POST','/api/v1/user',admin,{'name':'Netatmo template test','email':email,'password':pw,'phone_number':'2025550102','remark':'isolated native import'})
    target=api('POST','/api/v1/login',body={'email':email,'password':pw})['token']
    assert api('GET','/api/v1/user/tenant/id',target)!=api('GET','/api/v1/user/tenant/id',tenant)
    installed=request('POST','/api/v1/device/template/market/install',target,{'market_template_id':ident,'version':'1.0.0','market_token':'fixture-local-only'})
    other=installed['device_config_id']
    imported=request('GET','/api/v1/device_config/'+other,target)
    assert other!=config_id and imported['native_thing_model_id']!=mid
    assert imported['protocol_type']=='netatmo-weather' and imported['device_conn_type']=='B'
    assert json.loads(imported.get('protocol_config') or '{}')==(cfg['protocol_config'] or {})
    model=request('GET',f'/api/v2/thing-models/{imported["native_thing_model_id"]}/versions/{imported["native_thing_model_revision"]}',target)
    assert fields(model['model'])==fields(doc['model'])
    # Verify source/target model visibility through the actual API.
    for token,path in ((target,f'/api/v2/thing-models/{mid}/versions/{source["native_thing_model_revision"]}'),(tenant,f'/api/v2/thing-models/{imported["native_thing_model_id"]}/versions/{imported["native_thing_model_revision"]}')):
        try:
            request('GET',path,token)
        except RuntimeError: pass
        else: raise AssertionError('foreign model visible')
    assert request('GET','/api/v1/device/detail/'+device_id,tenant)['device_config_id']==config_id
    missing=installed.get('missing_plugins') or []
    # Classification is independent of source dependency. Capture actual result.
    assert all(item.get('plugin_name')=='netatmo-weather' for item in missing)
    folder=pathlib.Path(os.environ['TP819_EVIDENCE'])
    (folder/'template-captured.json').write_text(raw+'\n')
    (folder/'template-import-summary.json').write_text(json.dumps({'fields':sorted(fields(model['model'])),'source_protocol':cfg['protocol_type'],'import_protocol':imported['protocol_type'],'source_model_id':mid,'import_model_id':imported['native_thing_model_id'],'source_checksum':dep['source_checksum'],'dependency_checksum':dep['dependency_checksum'],'missing_plugins':missing,'cross_tenant_model_visibility_denied':True,'source_binding_preserved':True},ensure_ascii=False,indent=2)+'\n')
    print('PASS actual native weather template export and second-tenant import; independent models, source binding preserved and provider configuration excluded',flush=True)
