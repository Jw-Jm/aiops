#!/usr/bin/env python3
"""Retire only the finite owned canary and select its actual retained facts."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import uuid

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/arm64-release-qualification-20261130'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-final'
BASE = ROOT / 'artifacts/current-release/resume-20261130'
owner = json.loads((P / 'owner.json').read_text())
ENV = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
K = ['kubectl', '--context', 'kind-' + owner['name'], '-n', 'ops-system']
assert json.loads((E / 'install-business-receipt.json').read_text())['exitCode'] == 0
assert json.loads((E / 'native-source-qualification.json').read_text())['status'] == 'passed'
fixture = json.loads((E / 'owned-native-canary.json').read_text())
pod = json.loads(subprocess.check_output(K + ['get', 'pod', fixture['name'], '-o', 'json'], env=ENV))
assert pod['metadata']['uid'] == fixture['podUID']
assert pod['metadata']['labels']['ops.platform.io/test-owner'] == owner['owner']
tenant = str(uuid.UUID(json.loads((BASE / 'business-values.json').read_text())['humanAuth']['tenantId']))
canonical = f"k8s+v1://{tenant}/{owner['clusterUID']}/core/Pod/{str(uuid.UUID(fixture['podUID']))}"
# Do not delete the finite observation fixture until a real durable archive
# exists; a Ready Pod is not proof of archive completion.
deadline = time.monotonic() + 120
while True:
    sql = f"SELECT count(*) FROM platform.evidence_metadata WHERE tenant_id='{tenant}' AND canonical_id='{canonical}' AND namespace='ops-system' AND replay_state='archived_verified' AND NOT deleting"
    archived = subprocess.check_output(K + ['exec', 'ops-postgresql-0', '--', 'psql', '-U', 'ops_bootstrap', '-d', 'ops', '-At', '-c', sql], env=ENV).decode().strip()
    if int(archived) > 0:
        break
    assert time.monotonic() < deadline, 'no actual durable canary archive; fixture retained'
    time.sleep(2)
with tempfile.NamedTemporaryFile(mode='w', suffix='.json') as file:
    json.dump(dict(apiVersion='v1', kind='DeleteOptions', preconditions=dict(uid=fixture['podUID'])), file)
    file.flush()
    subprocess.run(K + ['delete', '--raw=/api/v1/namespaces/ops-system/pods/' + fixture['name'], '-f', file.name], env=ENV, check=True, capture_output=True)
subprocess.run(K + ['wait', '--for=delete', 'pod/' + fixture['name'], '--timeout=60s'], env=ENV, check=True)
items = json.loads(subprocess.check_output(K + ['get', 'pods,services,pvc', '-o', 'json'], env=ENV))['items']
counts = {kind: sum(item['kind'] == kind for item in items) for kind in ['Pod', 'Service', 'PersistentVolumeClaim']}
assert counts == {'Pod': 12, 'Service': 11, 'PersistentVolumeClaim': 6}, counts
(E / 'steady-inventory.json').write_text(json.dumps(dict(status='passed', removedFiniteCanaryUID=fixture['podUID'], counts=counts,
    items=[dict(kind=item['kind'], name=item['metadata']['name'], uid=item['metadata']['uid']) for item in items]), indent=2) + '\n')
tenant = str(uuid.UUID(json.loads((BASE / 'business-values.json').read_text())['humanAuth']['tenantId']))
cluster = str(uuid.UUID(owner['clusterUID']))
uid = str(uuid.UUID(fixture['podUID']))
canonical = f'k8s+v1://{tenant}/{cluster}/core/Pod/{uid}'
def query(where, limit):
    sql = f"SELECT COALESCE(json_agg(x),'[]') FROM (SELECT evidence_id::text AS id,canonical_id,namespace,content_digest,metadata->>'observedTo' AS observed_to FROM platform.evidence_metadata WHERE tenant_id='{tenant}' AND replay_state='archived_verified' AND NOT deleting AND ({where}) ORDER BY metadata->>'observedTo' DESC,evidence_id LIMIT {limit}) x"
    return json.loads(subprocess.check_output(K + ['exec', 'ops-postgresql-0', '--', 'psql', '-U', 'ops_bootstrap', '-d', 'ops', '-At', '-c', sql], env=ENV))
history = query(f"canonical_id='{canonical}' AND namespace='ops-system'", 1)
assert history and history[0]['canonical_id'] == canonical
other = query(f"namespace='ops-system' AND canonical_id!='{canonical}'", 2)
foreign = query("namespace='kube-system'", 1)
assert len(other) == 2 and foreign
(E / 'history-read-fixture.json').write_text(json.dumps(dict(status='prepared', tenantId=tenant, clusterUID=cluster,
    namespaceUID=fixture['namespaceUID'], deletedPodUID=uid, currentPodAbsent=True, historicalFact=history[0],
    scopedArchivedFacts=history+other, outsideNamespaceFact=foreign[0],
    scope='actual persisted archive metadata oracle; permission and decryption must still pass through the native HTTP API'), indent=2) + '\n')
print('Finite canary removed; actual historical UID and three scoped retained facts selected without altering them')
