#!/usr/bin/env python3
"""Observe refusal before destructive writes; remove the owned foreign-resource fixture."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import uuid

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
E = ROOT / 'docs/evidence/project-continuation-20261129/final-recovery'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
ENV = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
owner = json.loads((P / 'owner.json').read_text())
CTX = 'kind-' + owner['name']
tool = str(BASE / 'opsctl-host')


def read(args):
    return json.loads(subprocess.check_output(['kubectl', '--context', CTX, *args, '-o', 'json'], env=ENV))


before = read(['get', 'namespace', 'ops-system'])
namespace_uid = before['metadata']['uid']
installation = before['metadata']['labels']['ops.platform.io/installation-id']
claims = {c['metadata']['uid'] for c in read(['-n', 'ops-system', 'get', 'pvc'])['items']}
check = subprocess.run([tool, 'environment', 'check', '--context', CTX, '--namespace', 'ops-system'], env=ENV, capture_output=True)
assert check.returncode != 0 and json.loads(check.stdout)['state'] == 'RESIDUAL'
cases = [dict(name='repeated initialization check', rejected=True, state='RESIDUAL')]
base = [tool, 'environment', 'reset', '--context', CTX, '--namespace', 'ops-system', '--previous-namespace-uid', namespace_uid, '--previous-installation-id', installation]
wrong = list(base)
wrong[wrong.index('--previous-namespace-uid') + 1] = str(uuid.uuid4())
result = subprocess.run(wrong, env=ENV, capture_output=True)
assert result.returncode != 0 and not json.loads(result.stdout)['applied']
cases.append(dict(name='wrong namespace UID', rejected=True, applied=False))
name = 'ops-acceptance-unowned-' + uuid.uuid4().hex[:8]
obj = dict(apiVersion='v1', kind='ConfigMap', metadata=dict(name=name, namespace='ops-system', labels={'ops.platform.io/test-owner': owner['owner']}), data={'purpose': 'finite unowned-resource refusal fixture'})
created = json.loads(subprocess.check_output(['kubectl', '--context', CTX, 'create', '-f', '-', '-o', 'json'], env=ENV, input=json.dumps(obj).encode()))
try:
    result = subprocess.run(base, env=ENV, capture_output=True)
    assert result.returncode != 0 and not json.loads(result.stdout)['applied']
    assert b'refuses unowned resource' in result.stderr
    cases.append(dict(name='unowned resource in otherwise owned installation', rejected=True, applied=False))
finally:
    options = dict(apiVersion='v1', kind='DeleteOptions', preconditions=dict(uid=created['metadata']['uid']))
    with tempfile.NamedTemporaryFile(mode='w', prefix='ops-negative-fixture-', suffix='.json') as file:
        json.dump(options, file)
        file.flush()
        subprocess.run(['kubectl', '--context', CTX, 'delete', '--raw=/api/v1/namespaces/ops-system/configmaps/' + name, '-f', file.name], env=ENV, capture_output=True, check=True)
after = read(['get', 'namespace', 'ops-system'])
assert after['metadata']['uid'] == namespace_uid
assert {c['metadata']['uid'] for c in read(['-n', 'ops-system', 'get', 'pvc'])['items']} == claims
# The original management kubeconfig remains read-only for the cross-cluster case.
result = subprocess.run([tool, 'license', 'verify', '--context', 'orbstack', '--file', str(P / 'cluster.lic')], capture_output=True)
assert result.returncode != 0 and b'CLUSTER' in result.stderr.upper()
cases.append(dict(name='real different-cluster license verification', rejected=True, operation='read-only verify; no install or cleanup'))
(E / 'negative-preflight-acceptance.json').write_text(json.dumps(dict(status='passed', clusterUID=owner['clusterUID'],
    cases=cases, namespaceIdentityUnchanged=True, sixClaimIdentitiesUnchanged=len(claims) == 6,
    temporaryConfigMapRemoved=True, mainEnvironmentMutated=False), indent=2) + '\n')
print('Residual, wrong UID, foreign resource and cross-cluster license refusals observed without destructive writes')
