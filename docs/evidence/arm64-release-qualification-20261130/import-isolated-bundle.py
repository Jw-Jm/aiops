#!/usr/bin/env python3
"""Use the delivered Linux installer to import into one owned cold node store."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tarfile

import yaml

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/resume-20261130'
E = ROOT / 'docs/evidence/arm64-release-qualification-20261130'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-final'
owner = json.loads((P / 'owner.json').read_text())
node = owner['nodeContainerID']
CTX = 'kind-' + owner['name']
env = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}


def run(args, **kwargs):
    return subprocess.check_output(args, env=env, stderr=subprocess.PIPE, **kwargs)


actual = json.loads(run(['docker', 'inspect', node]))[0]
assert actual['Config']['Labels']['io.x-k8s.kind.cluster'] == owner['name']
before = run(['docker', 'exec', node, 'ctr', '--namespace', 'k8s.io', 'images', 'list', '--quiet'])
(E / 'isolated-node-images-before.txt').write_bytes(before)
manifest = json.loads((BASE / 'bundle/bundle.lock.json').read_text())
platform_refs = []
spec = json.loads((BASE / 'materials/build-spec.json').read_text())
for material in manifest['materials']:
    if material['kind'] != 'container-image':
        continue
    path = Path(next(f['source'] for f in spec['files'] if f['path'] == material['payloadRef']))
    with tarfile.open(path) as archive:
        for row in json.load(archive.extractfile('index.json'))['manifests']:
            digest = row['digest']
            assert digest.encode() not in before, 'platform image already present before cold import'
            platform_refs.append(digest)
admin = yaml.safe_load(run(['docker', 'exec', node, 'cat', '/etc/kubernetes/admin.conf']))
old_context = admin['current-context']
next(x for x in admin['contexts'] if x['name'] == old_context)['name'] = CTX
admin['current-context'] = CTX
raw = yaml.safe_dump(admin).encode()
run(['docker', 'exec', '-i', node, 'sh', '-ec', 'umask 077; cat > /etc/ops-acceptance-kubeconfig'], input=raw)
trust = Path.home() / '.local/share/ops-platform/task-2.7-core/bundle-trust-public.pem'
run(['docker', 'exec', '-i', node, 'sh', '-ec', 'cat > /etc/ops-bundle-trust.pem'], input=trust.read_bytes())
args = ['docker', 'exec', '-e', 'KUBECONFIG=/etc/ops-acceptance-kubeconfig', '-e', 'GOMAXPROCS=2', '-e', 'GOMEMLIMIT=1GiB', node,
        '/media/release/bundle/opsctl', 'bundle', 'import', '--profile', '/media/release/profile-resolved.yaml',
        '--bundle', '/media/release/bundle', '--key', '/etc/ops-bundle-trust.pem', '--node-name', owner['name'] + '-control-plane',
        '--node-uid', owner['nodeUID'], '--containerd-address', '/run/containerd/containerd.sock', '--snapshotter', 'overlayfs']
with (E / 'isolated-native-import.stderr').open('wb') as error:
    result = subprocess.run(args, env=env, stdout=subprocess.PIPE, stderr=error, timeout=1200)
(E / 'isolated-native-import.stdout').write_bytes(result.stdout)
assert result.returncode == 0, 'native import failed; stdout/stderr retained'
report = json.loads(result.stdout)
(E / 'isolated-native-import.json').write_text(json.dumps(report, indent=2) + '\n')
assert report['verifiedNodes'] == {owner['name'] + '-control-plane': owner['nodeUID']}
assert report['imageOperation'] == 'node-local-verified-oci-import-no-pull'
after = run(['docker', 'exec', node, 'ctr', '--namespace', 'k8s.io', 'images', 'list', '--quiet'])
(E / 'isolated-node-images-after.txt').write_bytes(after)

# A NetworkPolicy-capable cluster is an explicit target prerequisite. Reuse its
# already reviewed exact local image, independently from platform Bundle inputs.
network = Path.home() / '.local/state/ops/generic-k8s-offline-20261008/network-prerequisite/kube-router.tar'
expected = 'sha256:fec5ac13d36a812636d545263fda75e5b729ac9dac624f1f19f1170d3372324b'
with tarfile.open(network) as archive:
    data = archive.extractfile('blobs/sha256/' + expected.split(':')[1]).read()
    assert 'sha256:' + hashlib.sha256(data).hexdigest() == expected
run(['docker', 'exec', node, 'ctr', '--namespace', 'k8s.io', 'images', 'import', '--digests', '--base-name',
     'docker.io/cloudnativelabs/kube-router', '--platform', 'linux/arm64', '--local', '/media/network-prerequisite/kube-router.tar'])
text = (ROOT / 'deploy/dev-network/kube-router-policy-only.yaml').read_text().replace('imagePullPolicy: IfNotPresent', 'imagePullPolicy: Never')
prior = run(['kubectl', '--context', CTX, '-n', 'ops-dev-network', 'get', 'daemonset', 'ops-dev-network', '--ignore-not-found', '-o', 'json'])
if prior:
    daemon = json.loads(prior)
    assert daemon['metadata']['labels']['ops.platform.io/release'] == 'ops-dev-network'
    for container in daemon['spec']['template']['spec']['containers']:
        assert container['image'].endswith('@' + expected) and container['imagePullPolicy'] == 'Never'
else:
    run(['kubectl', '--context', CTX, 'create', '-f', '-'], input=text.encode())
run(['kubectl', '--context', CTX, '-n', 'ops-dev-network', 'rollout', 'status', 'daemonset/ops-dev-network', '--timeout=120s'])
# The target storage helper must also use a qualified preloaded platform image.
cm = json.loads(run(['kubectl', '--context', CTX, '-n', 'local-path-storage', 'get', 'configmap', 'local-path-config', '-o', 'json']))
helper = yaml.safe_load(cm['data']['helperPod.yaml'])
for container in helper['spec']['containers']:
    container.update(image='docker.io/library/postgres@sha256:75731e2765e7d0c8bb7dea960ef3bdcde68d16314991ab2057a2a74ea0fff257', imagePullPolicy='Never')
cm['data']['helperPod.yaml'] = yaml.safe_dump(helper)
run(['kubectl', '--context', CTX, '-n', 'local-path-storage', 'replace', '-f', '-'], input=json.dumps(cm).encode())
b = json.loads((BASE / 'business-values.json').read_text())
b['collection']['containerRuntime'] = 'containerd'
(BASE / 'business-values.json').write_text(json.dumps(b, indent=2) + '\n')
(E / 'cold-import-and-prerequisites.json').write_text(json.dumps(dict(status='passed', clusterUID=owner['clusterUID'],
    distinctTargetImageDigestsAbsentBeforeImport=len(set(platform_refs)), pullOperations=0,
    networkPolicyPrerequisite=expected, networkPolicyPrerequisiteIsOutsidePlatformBundle=True,
    targetStorageHelperUsesQualifiedPreloadedPostgresql=True, activeEnvironmentModified=False), indent=2) + '\n')
print('Delivered Linux installer imported exact Bundle into cold owned ARM64 containerd store; prerequisites ready')
