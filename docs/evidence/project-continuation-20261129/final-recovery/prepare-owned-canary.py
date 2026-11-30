#!/usr/bin/env python3
"""Bind source probes to an actual finite Pod inside their declared namespace."""
import datetime
import json
import os
from pathlib import Path
import subprocess

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
E = ROOT / 'docs/evidence/project-continuation-20261129/final-recovery'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
env = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
owner = json.loads((P / 'owner.json').read_text())
ctx = 'kind-' + owner['name']
receipt = json.loads((E / 'install-bootstrap.json').read_text())
b = json.loads((BASE / 'business-values.json').read_text())
name = 'ops-offline-install-canary'
pod = dict(apiVersion='v1', kind='Pod', metadata=dict(name=name, namespace='ops-system', labels={
    'ops.platform.io/test-owner': owner['owner'], 'ops.platform.io/installation-id': receipt['installationId']}),
    spec=dict(restartPolicy='Never', activeDeadlineSeconds=14400, automountServiceAccountToken=False,
              securityContext=dict(runAsNonRoot=True, runAsUser=65532, runAsGroup=65532, seccompProfile=dict(type='RuntimeDefault')),
              containers=[dict(name='native-canary', image='docker.io/library/postgres@sha256:75731e2765e7d0c8bb7dea960ef3bdcde68d16314991ab2057a2a74ea0fff257',
                  imagePullPolicy='Never', command=['/bin/bash', '-ec', 'while true; do echo ops-owned-offline-native-canary; sleep 5; done'],
                  readinessProbe=dict(exec={'command': ['/bin/true']}, periodSeconds=3),
                  resources=dict(requests=dict(cpu='10m', memory='16Mi'), limits=dict(cpu='100m', memory='64Mi')),
                  securityContext=dict(allowPrivilegeEscalation=False, readOnlyRootFilesystem=True, capabilities=dict(drop=['ALL']))) ]))
raw = subprocess.check_output(['kubectl', '--context', ctx, 'create', '-f', '-', '-o', 'json'], env=env, input=json.dumps(pod).encode())
actual = json.loads(raw)
subprocess.run(['kubectl', '--context', ctx, '-n', 'ops-system', 'wait', '--for=condition=Ready', 'pod/' + name, '--timeout=60s'], env=env, check=True)
uid = actual['metadata']['uid']
tenant = b['sp06']['tenants'][0]
for source in b['sp04']['sources']:
    source['ScopeProbe'].update(resourceCanonicalId=f"k8s+v1://{tenant}/{owner['clusterUID']}/core/Pod/{uid}", namespace='ops-system',
        **{'from': actual['metadata']['creationTimestamp'], 'to': datetime.datetime.now(datetime.timezone.utc).isoformat()})
(BASE / 'business-values.json').write_text(json.dumps(b, indent=2) + '\n')
(E / 'owned-native-canary.json').write_text(json.dumps(dict(name=name, podUID=uid, namespaceUID=receipt['namespaceUid'],
    clusterUID=owner['clusterUID'], sourceScope='ops-system', fixtureDeadlineSeconds=14400,
    sourceAnalysisQualified=False, activeEnvironmentModified=False), indent=2) + '\n')
print('Finite native canary created; positive probes now use an actual in-scope UID')
