#!/usr/bin/env python3
"""Preserve every diagnostic result, including degraded states, without promoting the failed gate."""
import datetime
import http.client
import importlib.util
import json
from pathlib import Path
import time

E = Path(__file__).resolve().parent
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
owner = json.loads((P / 'owner.json').read_text())
initial = json.loads((E / 'steady-runtime-observation.json').read_text())
assert initial['status'] == 'failed' and initial['failure']['strictGatePassed'] is False
spec = importlib.util.spec_from_file_location('diagnostic_api', E / 'api-read.py')
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
end_at = datetime.datetime(2026, 11, 30, 4, 10, tzinfo=datetime.timezone.utc).timestamp()
assert time.time() < end_at
def fully_ready(sample):
    capability = sample.get('capability', {})
    data = capability.get('data')
    return (capability.get('status') == 200 and isinstance(data, dict) and
            data.get('apiReady') is True and data.get('graphReady') is True and
            data.get('sourceDegraded') is False)
assert fully_ready(dict(capability=dict(status=200, data=dict(apiReady=True, graphReady=True, sourceDegraded=False))))
assert not any(fully_ready(value) for value in [{}, dict(capability=dict(status=503, data=None)),
    dict(capability=dict(status=200, data=dict(apiReady=True, graphReady=False, sourceDegraded=True)))])
report = dict(status='running_diagnostics_after_failed_gate', payloadDigest=initial['payloadDigest'],
              clusterUID=owner['clusterUID'], strictSteadyGatePassed=False,
              initialFailure=initial['failure'], samples=[],
              scope='read-only capability/resource sampling after strict gate failure; no source of acceptance promotion')
with module.API() as api:
    api.session()
    while time.time() < end_at:
        sample = dict(at=datetime.datetime.now(datetime.timezone.utc).isoformat())
        for kind, path in [('capability', '/api/v1/capabilities?clusterUid=' + owner['clusterUID']),
                           ('resource', '/api/v1/resources?clusterUid=' + owner['clusterUID'] + '&limit=1')]:
            connection = http.client.HTTPConnection('127.0.0.1', 28082, timeout=10)
            try:
                connection.request('GET', path, headers={'Origin': module.origin, 'Sec-Fetch-Site': 'same-origin',
                                                       'Cookie': '__Host-ops-session=' + api.cookie})
                reply = connection.getresponse()
                body = json.loads(reply.read())
                value = dict(status=reply.status, requestId=body.get('requestId'), code=body.get('code'),
                             meta=body.get('meta'))
                if kind == 'capability':
                    value['data'] = body.get('data')
                else:
                    value['message'] = body.get('message')
                    value['error'] = body.get('error')
                sample[kind] = value
            except (OSError, ValueError, http.client.HTTPException) as error:
                sample[kind] = dict(transportError=type(error).__name__)
            finally:
                connection.close()
        report['samples'].append(sample)
        report['observedSamples'] = len(report['samples'])
        report['capabilityNotFullyReadySamples'] = sum(not fully_ready(sample) for sample in report['samples'])
        (E / 'capability-transition-observation.json').write_text(json.dumps(report, indent=2) + '\n')
        time.sleep(min(5, max(0, end_at-time.time())))
report.update(status='completed_diagnostics_strict_gate_still_failed', endedAt=datetime.datetime.now(datetime.timezone.utc).isoformat())
(E / 'capability-transition-observation.json').write_text(json.dumps(report, indent=2) + '\n')
print('Detailed capability diagnostics completed; original strict gate remains failed')
