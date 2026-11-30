#!/usr/bin/env python3
"""Capture capability/resource bodies around the next natural watch renewal; no writes."""
import datetime
import http.client
import importlib.util
import json
from pathlib import Path
import time

E = Path(__file__).resolve().parent
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
owner = json.loads((P / 'owner.json').read_text())
assert owner['clusterUID'] == '7d3082a2-6333-46de-916c-2cba2c8c1495'
spec = importlib.util.spec_from_file_location('renewal_api', E / 'api-read.py')
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
api = module.API()  # Reuse the explicitly owned diagnostic forward, without creating or stopping it.
assert api.session()['tenantId'] == json.loads((module.r / 'business-values.json').read_text())['humanAuth']['tenantId']
start = datetime.datetime(2026, 11, 30, 3, 33, 45, tzinfo=datetime.timezone.utc).timestamp()
end = datetime.datetime(2026, 11, 30, 3, 35, 15, tzinfo=datetime.timezone.utc).timestamp()
assert time.time() < start
report = dict(status='waiting_for_natural_renewal', clusterUID=owner['clusterUID'],
              sourceWatchTimeoutSeconds=1800, samples=[], mutations=0,
              scope='natural next renewal, full public capability body and resource metadata; does not reconstruct the lost first response')
output = E / 'watch-renewal-http-observation.json'
assert not output.exists()
output.write_text(json.dumps(report, indent=2) + '\n')
while time.time() < start:
    time.sleep(min(5, start-time.time()))
report['status'] = 'capturing'
while time.time() < end:
    row = dict(at=datetime.datetime.now(datetime.timezone.utc).isoformat())
    for kind, path in [('capability', '/api/v1/capabilities?clusterUid=' + owner['clusterUID']),
                       ('resource', '/api/v1/resources?clusterUid=' + owner['clusterUID'] + '&limit=1')]:
        connection = http.client.HTTPConnection('127.0.0.1', 28082, timeout=10)
        try:
            connection.request('GET', path, headers={'Origin': module.origin, 'Sec-Fetch-Site': 'same-origin',
                                                   'Cookie': '__Host-ops-session=' + api.cookie})
            reply = connection.getresponse()
            body = json.loads(reply.read())
            observation = dict(at=datetime.datetime.now(datetime.timezone.utc).isoformat(), status=reply.status,
                               requestId=body.get('requestId'), code=body.get('code'), meta=body.get('meta'))
            if kind == 'capability':
                observation['data'] = body.get('data')
            else:
                observation['error'] = body.get('error')
                observation['message'] = body.get('message')
            row[kind] = observation
        except (OSError, ValueError, http.client.HTTPException) as error:
            row[kind] = dict(transportError=type(error).__name__)
        finally:
            connection.close()
    report['samples'].append(row)
    output.write_text(json.dumps(report, indent=2) + '\n')
    time.sleep(min(1, max(0, end-time.time())))
report.update(status='completed', endedAt=datetime.datetime.now(datetime.timezone.utc).isoformat())
output.write_text(json.dumps(report, indent=2) + '\n')
print('Natural watch-renewal HTTP observation captured; no runtime writes')
