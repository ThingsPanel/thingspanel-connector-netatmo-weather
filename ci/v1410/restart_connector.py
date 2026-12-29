import os,subprocess,json,re,sys
assert os.getuid()==0 and os.environ.get('GITHUB_ACTIONS')=='true'
expected=sys.argv[1]
assert re.fullmatch(r'sha256:[0-9a-f]{64}',expected)
agent='tp-agent-'+os.environ['TP819_PROJECT']
def cmd(*a):return subprocess.check_output(a,text=True,stderr=subprocess.DEVNULL,timeout=45)
ledger=json.loads(cmd('docker','exec',agent,'cat','/run/agent/state/state.json.activation'))
cid=ledger['instances']['netatmo-weather']['container_id']
assert re.fullmatch(r'[0-9a-f]{64}',cid)
observed=json.loads(cmd('docker','inspect','--format','{{json .}}',cid))
assert observed['Image']==expected and observed['State']['Running']
cmd('docker','restart',cid)
observed=json.loads(cmd('docker','inspect','--format','{{json .}}',cid))
assert observed['Image']==expected and observed['State']['Running']
