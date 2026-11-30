#!/usr/bin/env python3
"""Verify archive emptiness, then exercise signed fresh reset on the owned target."""
import datetime
import hashlib
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import time

import boto3
from botocore.config import Config

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
E = ROOT / 'docs/evidence/project-continuation-20261129'
P = Path.home() / '.local/share/ops-platform/acceptance-20261129-5h'
owner = json.loads((P / 'owner.json').read_text())
CTX = 'kind-' + owner['name']
ENV = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig'), 'GOMAXPROCS': '2'}
tool = str(BASE / 'opsctl-host')
manifest = json.loads((BASE / 'bundle/bundle.lock.json').read_text())
assert json.loads((E / 'candidate-native-bundle-verification.json').read_text())['payloadDigest'] == manifest['payload']['digest']


def run(args, **kwargs):
    return subprocess.check_output(args, env=ENV, stderr=subprocess.PIPE, **kwargs)


assert run(['kubectl', '--context', CTX, 'get', 'namespace', 'kube-system', '-o', 'jsonpath={.metadata.uid}']).decode() == owner['clusterUID']
old = json.loads(run(['kubectl', '--context', CTX, 'get', 'namespace', 'ops-system', '-o', 'json']))
assert old['metadata']['labels']['ops.platform.io/managed-by'] == 'opsctl-bootstrap'
old_uid, old_id = old['metadata']['uid'], old['metadata']['labels']['ops.platform.io/installation-id']
volumes = []
for claim in json.loads(run(['kubectl', '--context', CTX, '-n', 'ops-system', 'get', 'pvc', '-o', 'json']))['items']:
    volume = json.loads(run(['kubectl', '--context', CTX, 'get', 'pv', claim['spec']['volumeName'], '-o', 'json']))
    volumes.append(dict(claimUID=claim['metadata']['uid'], volumeUID=volume['metadata']['uid'], name=volume['metadata']['name'], path=volume['spec']['hostPath']['path']))
assert len(volumes) == 6
host = 'ops-seaweedfs-s3.ops-system.svc.cluster.local'
forward = subprocess.Popen(['kubectl', '--context', CTX, '-n', 'ops-system', 'port-forward', 'svc/ops-seaweedfs-s3', '28333:8333'], env=ENV, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
original = socket.getaddrinfo
try:
    for _ in range(100):
        try:
            socket.create_connection(('127.0.0.1', 28333), 1).close()
            break
        except OSError:
            time.sleep(0.2)
    socket.getaddrinfo = lambda name, *args, **kwargs: original('127.0.0.1' if name == host else name, *args, **kwargs)
    credential = json.loads((P / 'archive-bootstrap-private.json').read_text())
    client = boto3.client('s3', endpoint_url='https://' + host + ':28333', aws_access_key_id=credential['accessKey'], aws_secret_access_key=credential['secretKey'], region_name='us-east-1', verify=str(P / 'archive-ca.pem'), config=Config(proxies={}, s3={'addressing_style': 'path'}, connect_timeout=5, read_timeout=20))
    versions = client.list_object_versions(Bucket='ops-owned-acceptance')
    assert not versions.get('Versions') and not versions.get('DeleteMarkers') and not versions.get('IsTruncated'), 'unexpected protected archive content; refuse fixture reset'
finally:
    socket.getaddrinfo = original
    forward.terminate()
    forward.wait(timeout=10)
old_backup = json.loads((P / 'openbao-static-backup.json').read_text())
old_tenant = json.loads((P / 'installation-identities.json').read_text())['tenantId']
retired = P / 'previous-installation'
retired.mkdir(mode=0o700)
keep = {'owner.json', 'kind.yaml', 'kubeconfig', 'cluster-request.json', 'cluster.lic', 'isolated-test-issuer', 'previous-installation'}
for path in list(P.iterdir()):
    if path.name not in keep:
        shutil.move(str(path), retired / path.name)
subprocess.run([sys.executable, str(E / 'prepare-install-inputs.py'), '--defer-profile-detection'], cwd=ROOT, env=ENV, check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
args = [tool, 'bootstrap', 'environment', '--config', str(P / 'environment.json'), '--secrets-file', str(P / 'dependency-secrets.json'),
        '--bundle', str(BASE / 'bundle'), '--key', str(Path.home() / '.local/share/ops-platform/task-2.7-core/bundle-trust-public.pem'),
        '--license-file', str(P / 'cluster.lic'), '--reset-existing', '--previous-namespace-uid', old_uid, '--previous-installation-id', old_id]
with (E / 'residual-reinstall-bootstrap.json').open('wb') as output, (E / 'residual-reinstall-bootstrap.stderr').open('wb') as error:
    subprocess.run(args, env=ENV, check=True, stdout=output, stderr=error, timeout=600, cwd=retired / 'installer-source')
receipt = json.loads((E / 'residual-reinstall-bootstrap.json').read_text())
assert receipt['previousEnvironmentReset']['after']['state'] == 'CLEAN'
assert receipt['namespaceUid'] != old_uid and receipt['installationId'] != old_id
for volume in volumes:
    result = subprocess.run(['docker', 'exec', owner['nodeContainerID'], 'test', '!', '-e', volume['path']], capture_output=True)
    assert result.returncode == 0, 'old backing storage still exists'
shutil.copyfile(E / 'residual-reinstall-bootstrap.json', E / 'install-bootstrap.json')
record = dict(status='passed', clusterUID=owner['clusterUID'], oldNamespaceUID=old_uid, newNamespaceUID=receipt['namespaceUid'],
    oldInstallationID=old_id, newInstallationID=receipt['installationId'], oldTenantID=old_tenant, oldStaticSealKeyID=old_backup['keyId'],
    oldVolumes=volumes, allSixOldBackingPathsAbsent=True, archiveVersionsBeforeReset=0, oldPrivateMaterialsRemoved=True,
    sameClusterLicenseRetained=True, payloadDigest=manifest['payload']['digest'], mainEnvironmentModified=False)
shutil.rmtree(retired)
(E / 'residual-reinstall-cleanup.json').write_text(json.dumps(record, indent=2) + '\n')
for operation, source, target in [('detect', 'profile-template.yaml', 'profile-detected.yaml'), ('resolve', 'profile-detected.yaml', 'profile-resolved.yaml')]:
    args = [tool, 'profile', operation, '--catalog', str(BASE / 'build-source-final/bundle/component-catalog.yaml'), '-f', str(BASE / source), '-o', str(BASE / target)]
    if operation == 'detect':
        args += ['--context', CTX]
    run(args)
print('Owned six-volume residual installation cleared and freshly bootstrapped; original cluster license reused')
