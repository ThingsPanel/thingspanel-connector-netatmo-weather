"""Wait for real platform subscriber readiness after stock scope refresh.
No credentials/health body printed. Does not publish telemetry or manipulate DB."""
from lab_api import *
import datetime
admin,_ = init()
minimum = datetime.datetime.now(datetime.timezone.utc)
for _ in range(48):
    try:
        report=api('GET','/api/v1/system/health/status',admin,timeout=10)
        if not isinstance(report,dict):raise RuntimeError('health shape')
        checked=datetime.datetime.fromisoformat(report['checked_at'].replace('Z','+00:00'))
        checks={r['key']:r['status'] for r in report['checks']}
        # Cached sample must be from after the scope change and actual new
        # subscriber health: a running HTTP container is insufficient.
        if checked>=minimum and all(checks.get(k)=='ok' for k in ('mqtt','worker','database','redis')):
            print('PASS actual post-scope-refresh native subscriber and worker healthy')
            break
    except (KeyError,ValueError,TypeError,RuntimeError): pass
    time.sleep(5)
else:
    raise RuntimeError('new actual platform MQTT subscriber readiness not established')
