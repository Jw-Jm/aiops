#!/usr/bin/env python3
"""Read-only main cutover checks; no additional test accounts or grants."""
import importlib.util
import json
from pathlib import Path
import uuid

E = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location('read_api', E / 'api-read.py')
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
cluster = json.loads((m.p / 'owner.json').read_text())['clusterUID']
with m.API() as api:
    tenant = api.session()['tenantId']
    path = '/api/v1/resources?clusterUid=' + cluster
    result = api.call('GET', path, headers={'X-Tenant-ID': str(uuid.uuid4())})
    assert result['data'] and all(row['tenantId'] == tenant for row in result['data'])
    api.call('GET', '/api/v1/resources?clusterUid=' + str(uuid.uuid4()), expected=(403, 404))
    assert api.call('GET', '/api/v1/admin/model-connections')['data'] == []
    users = api.call('GET', '/api/v1/admin/users')['data']
    assert len(users) == 1 and users[0]['loginName'] == 'ops-admin' and users[0]['status'] == 'active'
    api.cookie = ''
    api.call('GET', path, expected=(401, 403))
(E / 'main-read-boundaries.json').write_text(json.dumps(dict(status='passed', nativeTenantBoundDespiteSpoofedHeader=True, foreignClusterDenied=True, anonymousDenied=True, onlyOneNativeAccount=True, noModelConnections=True, newTestAccountCreated=False, scope='current administrator reads and three request boundaries; full role/revocation matrix reused only from exact-package qualification'), indent=2) + '\n')
print('Main native tenant, foreign-cluster and anonymous boundaries verified without creating accounts')
