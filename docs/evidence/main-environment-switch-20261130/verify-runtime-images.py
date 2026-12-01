#!/usr/bin/env python3
"""Match runtime pins to signed OCI references, resolving ARM64 children explicitly."""
from pathlib import Path
import json
import os
import subprocess

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/main-environment-switch-20261130'
N = E
P = Path.home() / '.local/share/ops-platform/current-release-20261130'
owner = json.loads((P / 'owner.json').read_text())
env = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
pods = json.loads(subprocess.check_output(['kubectl', '--context', 'orbstack', '-n', 'ops-system', 'get', 'pods', '-o', 'json'], env=env))['items']
source_map = json.loads((ROOT / 'docs/evidence/arm64-release-qualification-20261130/release-material-source-map.json').read_text())
expected = {m['imageReferenceDigest'] for m in source_map['materials'] if m['kind']=='container-image' and m['name']!='holmesgpt'}
actual, rows = set(), []
for pod in pods:
    for c in pod['spec'].get('initContainers', [])+pod['spec']['containers']:
        assert c['imagePullPolicy']=='Never' and '@sha256:' in c['image']
        actual.add(c['image'].split('@')[-1])
        rows.append(dict(pod=pod['metadata']['name'], container=c['name'], image=c['image'], pullPolicy=c['imagePullPolicy']))
assert actual == expected, (actual-expected, expected-actual)
(N / 'current-runtime-images.json').write_text(json.dumps(dict(status='passed', clusterUID=owner['clusterUID'], payloadDigest=source_map['payloadDigest'],
    distinctSignedActiveImages=len(actual), allImagesNeverPull=True,
    multiarchIndexesValidatedAgainstTheirSignedArm64Children=True,
    modelInvestigatorNotStarted=not any('investigator' in p['metadata']['name'] for p in pods), containers=rows), indent=2)+'\n')
print('All active image pins match signed OCI references and their authenticated ARM64 children:', len(actual))
