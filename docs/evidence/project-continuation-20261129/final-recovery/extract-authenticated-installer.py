#!/usr/bin/env python3
"""Use only signed delivered materials for detached source and migration setup."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tarfile

import zstandard

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
E = ROOT / 'docs/evidence/project-continuation-20261129/final-recovery'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
manifest = json.loads((BASE / 'bundle/bundle.lock.json').read_text())
verified = json.loads((E / 'candidate-native-bundle-verification.json').read_text())
assert verified['signatureVerified'] and verified['payloadDigest'] == manifest['payload']['digest']
selected = {m['name']: m for m in manifest['materials'] if m['name'] in ('opsctl-source', 'db-migrate-source', 'db-migrate', 'ops-platform-chart')}
assert len(selected) == 4
refs = {m['payloadRef']: m for m in selected.values()}
found = {}
with (BASE / 'bundle/payload.tar.zst').open('rb') as compressed, zstandard.ZstdDecompressor().stream_reader(compressed) as stream, tarfile.open(fileobj=stream, mode='r|') as archive:
    for member in archive:
        if member.name not in refs:
            continue
        material = refs[member.name]
        assert member.isfile()
        path = P / (material['name'] + ('.tar' if material['kind'] == 'source' else ''))
        with path.open('xb') as output:
            source = archive.extractfile(member)
            digest = hashlib.sha256()
            while data := source.read(1 << 20):
                digest.update(data)
                output.write(data)
        assert 'sha256:' + digest.hexdigest() == material['digest']
        found[material['name']] = path
assert len(found) == 4
source_root = P / 'installer-source'
source_root.mkdir(mode=0o700)
with tarfile.open(found['opsctl-source']) as archive:
    assert all(m.isfile() and not Path(m.name).is_absolute() and '..' not in Path(m.name).parts for m in archive.getmembers())
    archive.extractall(source_root, filter='data')
with tarfile.open(found['db-migrate-source']) as archive:
    for member in archive:
        if not member.name.startswith('migrations/'):
            continue
        assert member.isfile() and '..' not in Path(member.name).parts
        target = source_root / member.name
        target.parent.mkdir(parents=True, exist_ok=True)
        with archive.extractfile(member) as original:
            target.write_bytes(original.read())
recipes = 0
with tarfile.open(found['ops-platform-chart']) as archive:
    for member in archive:
        if '/files/registry/recipes/' not in member.name or not member.isfile():
            continue
        name = member.name.split('/files/registry/', 1)[1]
        assert '..' not in Path(name).parts and not Path(name).is_absolute()
        target = source_root / name
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(archive.extractfile(member).read())
        recipes += 1
assert recipes >= 9
for name in ('go.mod', 'bundle/component-catalog.yaml', 'deploy/profiles/kubernetes-containerd.yaml', 'migrations/00080_resource_history_coverage.sql', 'policies/tool/v1/tool.rego', 'policies/action/v1/action.rego'):
    assert (source_root / name).is_file(), name
assert subprocess.run(['git', '-C', str(source_root), 'rev-parse', '--show-toplevel'], capture_output=True).returncode != 0
owner = json.loads((P / 'owner.json').read_text())
node = owner['nodeContainerID']
assert json.loads(subprocess.check_output(['docker', 'inspect', node]))[0]['Config']['Labels']['io.x-k8s.kind.cluster'] == owner['name']
subprocess.run(['docker', 'exec', node, 'mkdir', '-p', '/opt/ops-delivered-install'], check=True)
subprocess.run(['docker', 'exec', node, 'rm', '-rf', '/opt/ops-delivered-install/migrations'], check=True)
subprocess.run(['docker', 'cp', str(found['db-migrate']), node + ':/opt/ops-delivered-install/db-migrate'], check=True)
subprocess.run(['docker', 'cp', str(source_root / 'migrations'), node + ':/opt/ops-delivered-install/migrations'], check=True)
subprocess.run(['docker', 'exec', node, 'chmod', '0555', '/opt/ops-delivered-install/db-migrate'], check=True)
(E / 'detached-installer-source.json').write_text(json.dumps(dict(status='prepared', sourceRootOutsideGit=True,
    materialDigests={k: v['digest'] for k, v in selected.items()}, publicProfilesPresent=True, migrationsThrough=80,
    linuxMigrationBinaryFromSignedPayload=True, defaultPolicyModulesFromSignedSource=True,
    signedChartRecipeFiles=recipes, suppliedFromWorkspace=False,
    scope='actual bootstrap and migration execution still require subsequent successful receipts'), indent=2) + '\n')
print('Detached installer source and Linux migration inputs extracted only from authenticated delivered payload')
