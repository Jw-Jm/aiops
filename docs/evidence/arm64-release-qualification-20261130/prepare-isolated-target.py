#!/usr/bin/env python3
"""Create an owned ARM64 acceptance cluster from authenticated cached prerequisites."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tarfile

import yaml

os.umask(0o077)
ROOT = Path.cwd()
EVIDENCE = ROOT / 'docs/evidence/arm64-release-qualification-20261130'
PRIVATE = Path.home() / '.local/share/ops-platform/acceptance-20261130-final'
PRIVATE.mkdir(mode=0o700, exist_ok=False)
NAME = 'ops-qualification-20261130'
NETWORK = NAME + '-isolated'
REF = 'kindest/node:v1.35.5@sha256:ce977ae6d65918d0b58a5f8b5e940429c2ce42fa3a5619ec2bbc60b949c0ac95'
NATIVE = 'sha256:625f4633a546aba1e159ab56e52f9111b1b5044a165cc64ffe46d15d3dd0b0bf'
PRIOR = Path.home() / '.local/state/ops/generic-k8s-offline-20261008'
archive = PRIOR / 'target-node-material/kind-node.oci.tar'


def run(args, **kwargs):
    return subprocess.check_output(args, **kwargs)


with tarfile.open(archive) as source:
    def blob(digest):
        data = source.extractfile('blobs/sha256/' + digest.split(':')[1]).read()
        assert 'sha256:' + hashlib.sha256(data).hexdigest() == digest
        return data
    index = json.loads(blob(REF.split('@')[1]))
    descriptor = next(x for x in index['manifests'] if x.get('platform', {}).get('architecture') == 'arm64' and x['platform']['os'] == 'linux')
    assert descriptor['digest'] == NATIVE
    manifest = json.loads(blob(NATIVE))
    config = json.loads(blob(manifest['config']['digest']))
    assert config['os'] == 'linux' and config['architecture'] == 'arm64'
    for layer in manifest['layers']:
        assert len(blob(layer['digest'])) == layer['size']
original = run(['kubectl', 'config', 'current-context']).decode().strip()
owner = dict(owner='arm64-release-qualification-20261130', name=NAME, network=NETWORK,
             kubeconfig=str(PRIVATE / 'kubeconfig'), priorContext=original, prerequisite=REF,
             nativeManifest=NATIVE, privateDirectory=str(PRIVATE), status='creating')
(PRIVATE / 'owner.json').write_text(json.dumps(owner, indent=2) + '\n')
with (EVIDENCE / 'target-node-load.log').open('wb') as log:
    subprocess.run(['docker', 'image', 'load', '--platform', 'linux/arm64', '-i', str(archive)], check=True, stdout=log, stderr=subprocess.STDOUT)
network_id = run(['docker', 'network', 'create', '--label', 'ops.platform.owner=arm64-release-qualification-20261130', NETWORK]).decode().strip()
owner['networkID'] = network_id
(PRIVATE / 'owner.json').write_text(json.dumps(owner, indent=2) + '\n')
target = ROOT / 'artifacts/current-release/resume-20261130'
config = dict(kind='Cluster', apiVersion='kind.x-k8s.io/v1alpha4', nodes=[dict(role='control-plane',
              labels={'ops.platform.io/test-owner': 'arm64-release-qualification-20261130'},
              extraMounts=[dict(hostPath=str(target), containerPath='/media/release', readOnly=True),
                           dict(hostPath=str(PRIOR / 'network-prerequisite'), containerPath='/media/network-prerequisite', readOnly=True)])])
(PRIVATE / 'kind.yaml').write_text(yaml.safe_dump(config, sort_keys=False))
env = {**os.environ, 'KUBECONFIG': str(PRIVATE / 'kubeconfig'), 'KIND_EXPERIMENTAL_PROVIDER': 'docker',
       'KIND_EXPERIMENTAL_DOCKER_NETWORK': NETWORK}
with (EVIDENCE / 'target-create.log').open('wb') as log:
    subprocess.run(['kind', 'create', 'cluster', '--name', NAME, '--image', REF, '--config', str(PRIVATE / 'kind.yaml'),
                    '--kubeconfig', str(PRIVATE / 'kubeconfig'), '--wait', '120s'], check=True, env=env, stdout=log, stderr=subprocess.STDOUT, timeout=240)
nodes = json.loads(run(['kubectl', '--kubeconfig', str(PRIVATE / 'kubeconfig'), 'get', 'nodes', '-o', 'json']))['items']
assert len(nodes) == 1 and nodes[0]['status']['nodeInfo']['architecture'] == 'arm64'
container = json.loads(run(['docker', 'inspect', NAME + '-control-plane']))[0]
assert container['Config']['Labels']['io.x-k8s.kind.cluster'] == NAME
firewall = '''set -eu
iptables -N OPS_ACCEPTANCE_EGRESS
for cidr in 127.0.0.0/8 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 169.254.0.0/16; do
  iptables -A OPS_ACCEPTANCE_EGRESS -d "$cidr" -j RETURN
done
iptables -A OPS_ACCEPTANCE_EGRESS -j REJECT
iptables -I OUTPUT 1 -j OPS_ACCEPTANCE_EGRESS
iptables -I FORWARD 1 -j OPS_ACCEPTANCE_EGRESS
ip6tables -N OPS_ACCEPTANCE_EGRESS
for cidr in ::1/128 fc00::/7 fe80::/10; do
  ip6tables -A OPS_ACCEPTANCE_EGRESS -d "$cidr" -j RETURN
done
ip6tables -A OPS_ACCEPTANCE_EGRESS -j REJECT
ip6tables -I OUTPUT 1 -j OPS_ACCEPTANCE_EGRESS
ip6tables -I FORWARD 1 -j OPS_ACCEPTANCE_EGRESS
'''
run(['docker', 'exec', '-i', container['Id'], 'bash', '-se'], input=firewall.encode())
blocked = subprocess.run(['docker', 'exec', container['Id'], 'timeout', '3', 'bash', '-c', 'exec 3<>/dev/tcp/1.1.1.1/443'], capture_output=True)
assert blocked.returncode != 0, 'public egress must be rejected before platform installation'
(EVIDENCE / 'target-firewall.txt').write_bytes(run(['docker', 'exec', container['Id'], 'iptables-save']))
owner.update(status='ready', nodeContainerID=container['Id'], nodeUID=nodes[0]['metadata']['uid'],
             clusterUID=json.loads(run(['kubectl', '--kubeconfig', str(PRIVATE / 'kubeconfig'), 'get', 'namespace', 'kube-system', '-o', 'json']))['metadata']['uid'],
             mainContextUnchanged=run(['kubectl', 'config', 'current-context']).decode().strip() == original,
             internalDockerNetwork=False, nodeOutputAndForwardPublicEgress='reject IPv4/IPv6; private cluster addresses allowed',
             directPublic443Rejected=True, platformInstalled=False)
(PRIVATE / 'owner.json').write_text(json.dumps(owner, indent=2) + '\n')
(EVIDENCE / 'isolated-target.json').write_text(json.dumps(owner, indent=2) + '\n')
print(json.dumps(owner))

# Pin the ARM64 emulator identity before any platform source captures it.
subprocess.run(["python3", str(EVIDENCE / "stabilize-owned-machine-id.py")], check=True)
