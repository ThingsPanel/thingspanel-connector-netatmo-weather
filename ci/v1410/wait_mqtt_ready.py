"""Wait for real platform subscriber readiness after stock scope refresh.
No credentials/health body printed. Does not publish telemetry or manipulate DB.
"""
from lab_api import *
import datetime
import collections
import re
admin,_ = init()
minimum = datetime.datetime.now(datetime.timezone.utc)
classes=collections.Counter()
required=('mqtt','worker','database','redis')
allowed=('ok','warning','critical','unknown')
for _ in range(48):
    try:
        report=api('GET','/api/v1/system/health/status',admin,timeout=10)
        if not isinstance(report,dict):raise ValueError('health shape')
        checked=datetime.datetime.fromisoformat(report['checked_at'].replace('Z','+00:00'))
        checks={r['key']:r['status'] for r in report['checks']}
        if checked<minimum:
            classes['no-new-sample']+=1
        else:
            for key in required:
                val=checks.get(key)
                classes['fresh-'+key+'-'+(val if val in allowed else 'missing')]+=1
            if all(checks.get(k)=='ok' for k in required):
                print('PASS actual post-scope-refresh native subscriber and worker healthy')
                break
    except RuntimeError as exc:
        m=re.search(r'HTTP (403|404|5[0-9][0-9])\b',str(exc))
        classes['http-'+m.group(1) if m else 'shape']+=1
    except (urllib.error.URLError,TimeoutError,OSError):
        classes['transport']+=1
    except (KeyError,ValueError,TypeError,AttributeError):
        classes['shape']+=1
    time.sleep(5)
else:
    for category,count in sorted(classes.items()):
        print('DIAG mqtt-readiness',category,count)
    raise RuntimeError('new actual platform MQTT subscriber readiness not established')
