"""Actual native model create/publish/config bind on disposable CE candidate.
No resource center publication, no hand-authored snapshot checksum.
"""
import pathlib
import hashlib
import json
import os
import re
from lab_api import api, ROOT

def create_and_bind(tenant, device_id):
    assert os.getuid()==0 and os.environ.get('GITHUB_ACTIONS')=='true'
    assert ROOT==pathlib.Path.cwd()
    assert re.fullmatch(r'[a-f0-9-]{36}',device_id)
    doc=json.loads((pathlib.Path(__file__).resolve().parents[2]/'docs/netatmo-namain/native-create-draft.json').read_text())
    def fields(d):
        return {p['identifier']:(p['kind'],p['valueType'],p['access'],p.get('unit','')) for p in d['fields']}
    assert len(fields(doc['model']))==6
    assert all(p['kind']=='TELEMETRY' and p['access']=={'read':True,'write':False,'observe':True} for p in doc['model']['fields'])
    def req(method,path,body=None,idem=None):
        headers={'Authorization':'Bearer '+tenant}
        if idem:headers['Idempotency-Key']='netatmo-model-'+hashlib.sha256((idem+device_id+json.dumps(body,sort_keys=True,ensure_ascii=False)).encode()).hexdigest()
        return api(method,path,tenant,body,headers=headers)
    draft=req('POST','/api/v2/thing-model-commands/create',doc,'create')
    mid=draft['modelID']
    published=req('POST','/api/v2/thing-model-commands/publish',{'modelID':mid,'expectedDraftRevision':draft['draftRevision'],'expectedResourcesRevision':draft['resourcesRevision'],'changelog':'Netatmo NAMain observations'},'publish')
    actual=req('GET',f'/api/v2/thing-models/{mid}/versions/{published["publishedRevision"]}')
    assert actual['modelID']==mid and len(actual['checksum'])==64
    assert fields(actual['model'])==fields(doc['model'])
    created=req('POST','/api/v1/device_config',{'name':doc['model']['name'],'device_type':'1','protocol_type':'netatmo-weather','device_conn_type':'B','voucher_type':'ACCESSTOKEN','protocol_config':'{}'})
    config_id=created if isinstance(created,str) else created['id']
    config=req('GET','/api/v1/device_config/'+config_id)
    req('PUT','/api/v1/device_config',{'id':config_id,'native_thing_model_id':mid,'native_thing_model_snapshot_id':actual['snapshotID'],'native_thing_model_revision':actual['publishedRevision'],'native_binding_revision':config.get('native_binding_revision',0)})
    config=req('GET','/api/v1/device_config/'+config_id)
    assert config['protocol_type']=='netatmo-weather' and config['device_conn_type']=='B' and config['native_thing_model_id']==mid and config['native_thing_model_snapshot_id']==actual['snapshotID']
    req('PUT','/api/v1/device/update/config',{'device_id':device_id,'device_config_id':config_id})
    device=req('GET','/api/v1/device/detail/'+device_id)
    assert device['device_config_id']==config_id
    print('PASS actual native NAMain read-only six-field model publish and same bound device configuration')
    return config_id
