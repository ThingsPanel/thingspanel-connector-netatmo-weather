"""Only the actual isolated Agent-owned process may satisfy lifetime checks."""
import os,subprocess,json,re,sys,pathlib
assert os.getuid()==0 and os.environ.get('GITHUB_ACTIONS')=='true'
action,expected=sys.argv[1:]
assert action in ('record','verify') and re.fullmatch(r'sha256:[0-9a-f]{64}',expected)
project=os.environ['TP819_PROJECT']
assert re.fullmatch(r'tp819-ci-[0-9]+-[0-9]+',project)
root=pathlib.Path(os.environ['TP819_LAB_DIR'])
assert root==pathlib.Path.cwd()
def cmd(*a):return subprocess.check_output(a,text=True,stderr=subprocess.DEVNULL,timeout=45)
record=json.loads(cmd('docker','exec','tp-agent-'+project,'cat','/run/agent/state/state.json.activation'))['instances']['netatmo-weather']
cid=record['container_id']
assert re.fullmatch(r'[0-9a-f]{64}',cid)
observed=json.loads(cmd('docker','inspect','--format','{{json .}}',cid))
assert observed['Image']==expected and observed['State']['Running'] is True
lifetime=(cid,observed['State']['StartedAt'],observed['RestartCount'])
assert isinstance(lifetime[1],str) and lifetime[1] and isinstance(lifetime[2],int)
private=root/'connector-lifetime.private.json'
if action=='record':
    with os.fdopen(os.open(private,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600),'w') as f:json.dump(lifetime,f)
else:
    assert tuple(json.loads(private.read_text()))==lifetime,'Agent connector process changed'
