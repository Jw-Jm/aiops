#!/usr/bin/env python3
"""Record actual authenticated business reads without promoting unknown coverage."""
import datetime
import importlib.util
import json
from pathlib import Path
import time

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/project-continuation-20261129/final-recovery'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
spec = importlib.util.spec_from_file_location('business_api', E / 'api-read.py')
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
owner = json.loads((P / 'owner.json').read_text())
cluster = owner['clusterUID']
paths = dict(license='/api/v1/license/status', overview='/api/v1/overview?clusterUid='+cluster,
             resources='/api/v1/resources?clusterUid='+cluster+'&limit=30', capabilities='/api/v1/capabilities?clusterUid='+cluster,
             findings='/api/v1/findings?clusterUid='+cluster, incidents='/api/v1/incidents?clusterUid='+cluster,
             models='/api/v1/admin/model-connections')
with m.API() as api:
    api.login((P / 'administrator-password').read_text())
    session = api.session()
    deadline = time.monotonic() + 240
    while True:
        try:
            result = api.call('GET', paths['capabilities'])['data']
            assert result['apiReady'] and result['graphReady'] and not result['sourceDegraded']
            break
        except AssertionError:
            if time.monotonic() >= deadline:
                raise
            time.sleep(3)
    checks = []
    for name, path in paths.items():
        body = api.call('GET', path)
        (E / ('native-business-' + name + '.json')).write_text(json.dumps(body, indent=2) + '\n')
        if name == 'models':
            assert body['data'] == []
        if name == 'resources':
            assert body['data'] and all(row['tenantId'] == session['tenantId'] for row in body['data'])
        if name == 'license':
            assert body['data']['status'] == 'ACTIVE'
        checks.append(dict(name=name, status=200))
    (E / 'native-business-read-acceptance.json').write_text(json.dumps(dict(status='passed', capturedAt=datetime.datetime.now(datetime.timezone.utc).isoformat(),
        clusterUID=cluster, tenantId=session['tenantId'], reads=checks, modelState='pending',
        scope='authenticated current-scope reads; partial/unknown states retained; not a full product or model acceptance'), indent=2) + '\n')
print('Seven actual authenticated native business reads passed; model remains pending')
