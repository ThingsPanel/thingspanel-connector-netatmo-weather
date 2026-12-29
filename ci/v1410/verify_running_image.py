"""Verify the actual activated official-Agent container, not a tag or health-only test."""
import json, os, re, subprocess, sys
expected=sys.argv[1]
assert re.fullmatch(r'sha256:[0-9a-f]{64}',expected)
agent='tp-agent-'+os.environ['TP819_PROJECT']
def run(*args):
    return subprocess.check_output(args,stderr=subprocess.DEVNULL,text=True,timeout=30)
ledger=json.loads(run('docker','exec',agent,'cat','/run/agent/state/state.json.activation'))
row=ledger['instances']['netatmo-weather']
cid=row['container_id']
assert re.fullmatch(r'[0-9a-f]{64}',cid)
assert re.fullmatch(r'tp-agent-prepared-[0-9a-f]{40}',row['container_name'])
observed=json.loads(run('docker','inspect','--format','{{json .}}',cid))
assert observed['Id']==cid and observed['State']['Running'] is True
assert observed['Image']==expected
