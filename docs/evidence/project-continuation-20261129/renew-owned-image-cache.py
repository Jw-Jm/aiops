#!/usr/bin/env python3
"""Remove platform image records only after owned namespace workloads are gone."""
import json
import os
from pathlib import Path
import subprocess
import tarfile

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
E = ROOT / 'docs/evidence/project-continuation-20261129'
P = Path.home() / '.local/share/ops-platform/acceptance-20261129-5h'
owner = json.loads((P / 'owner.json').read_text())
node = owner['nodeContainerID']
assert json.loads(subprocess.check_output(['docker', 'inspect', node]))[0]['Config']['Labels']['io.x-k8s.kind.cluster'] == owner['name']
env = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
pods = json.loads(subprocess.check_output(['kubectl', '--context', 'kind-' + owner['name'], '-n', 'ops-system', 'get', 'pods', '-o', 'json'], env=env))['items']
assert not pods, 'never remove images used by current namespace workloads'
digests = set(json.loads((E / 'retired-candidate-image-digests.json').read_text()))
spec = json.loads((BASE / 'materials/build-spec.json').read_text())
for material in spec['materials']:
    if material['kind'] != 'container-image':
        continue
    path = next(f['source'] for f in spec['files'] if f['path'] == material['payloadRef'])
    with tarfile.open(path) as archive:
        digests.update(d['digest'] for d in json.load(archive.extractfile('index.json'))['manifests'])
command = ['docker', 'exec', node, 'ctr', '--namespace', 'k8s.io', 'images']
before = subprocess.check_output(command + ['list', '--quiet']).decode().splitlines()
removed = [name for name in before if any(d in name for d in digests)]
for name in removed:
    subprocess.run(command + ['remove', name], capture_output=True, check=True)
after = subprocess.check_output(command + ['list', '--quiet']).decode()
assert not any(d in after for d in digests)
(E / 'final-owned-node-cold-cache.json').write_text(json.dumps(dict(status='passed', clusterUID=owner['clusterUID'],
    namespaceWorkloadsBeforeRemoval=0, removedImageReferences=removed, selectedPlatformDigestsAbsent=True,
    scope='owned node platform image records; control-plane/CNI and any shared layer content retained', mainDockerStoreModified=False), indent=2) + '\n')
print('Owned target contains no selected platform image records before final native import')
