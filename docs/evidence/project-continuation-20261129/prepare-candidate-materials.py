#!/usr/bin/env python3
"""Refresh one ARM64 release inventory from exact local inputs; never install it."""
import hashlib
import argparse
import gzip
import io
import importlib.util
import json
from pathlib import Path
import shutil
import subprocess
import tarfile

import yaml

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--runtime-dir', type=Path, default=BASE / 'runtime-final-arm64')
parser.add_argument('--frozen-source', type=Path, default=BASE / 'build-source-final')
parser.add_argument('--out', type=Path, default=BASE / 'materials')
args = parser.parse_args()
OUT = args.out.resolve()
assert OUT.is_relative_to(BASE) and OUT != BASE
OUT.mkdir(exist_ok=True)
FROZEN = args.frozen_source.resolve()
spec = json.loads((ROOT / 'artifacts/current-release/final-inputs/build-spec.json').read_text())
old = json.loads(json.dumps(spec))
# The sole current release uses native human identity. Do not ship a disabled
# identity server or its unused source payload in this release inventory.
spec['materials'] = [m for m in spec['materials'] if m['name'] not in ('keycloak', 'keycloak-source')]
refs = {m[k] for m in spec['materials'] for k in ('payloadRef', 'sbomRef', 'licenseRef')}
spec['files'] = [f for f in spec['files'] if f['path'] in refs]
loader = importlib.util.spec_from_file_location('prepare', ROOT / 'test/fixtures/offline-core/prepare-bundle-inputs.py')
prepare = importlib.util.module_from_spec(loader)
loader.loader.exec_module(prepare)
prepare.OUT = OUT
prepare.SYFT = ROOT / 'artifacts/current-release/tools/syft'


def sha(path):
    with path.open('rb') as stream:
        return 'sha256:' + hashlib.file_digest(stream, 'sha256').hexdigest()


def update(name, payload, bom=None, notices=None):
    material = next(m for m in spec['materials'] if m['name'] == name)
    material['digest'] = sha(payload)
    for key, path in [('payloadRef', payload), ('sbomRef', bom), ('licenseRef', notices)]:
        if path is not None:
            row = next(f for f in spec['files'] if f['path'] == material[key])
            row.update(source=str(path.resolve()), digest=sha(path), size=path.stat().st_size)


def scan(name, payload, oci=False):
    path = OUT / (name + '.spdx.json')
    path.write_bytes(prepare.run([str(prepare.SYFT), ('oci-archive:' if oci else 'file:') + str(payload), '-o', 'spdx-json']))
    assert json.loads(path.read_text())['spdxVersion'] == 'SPDX-2.3'
    return path


def source_bom(name, payload):
    path = OUT / (name + '.spdx.json')
    path.write_text(json.dumps(prepare.chart_spdx(payload, name, '1.1.0', 'NOASSERTION', 'NOASSERTION'), indent=2) + '\n')
    return path


# Authenticate every reused input against the previous signed manifest, not only
# the mutable preparation spec. Replaced inputs are independently bound below.
signed = json.loads((ROOT / 'artifacts/current-release/arm64/bundle.lock.json').read_text())
signed_files = {f['path']: f for f in signed['payload']['files']}
for row in old['files']:
    assert row['digest'] == signed_files[row['path']]['digest'], row['path']

runtime = args.runtime_dir.resolve()
rebuild = json.loads((runtime / 'offline-rebuild.json').read_text())
assert all(b['byteIdentical'] and sha(runtime / b['name']) == b['sha256'] for b in rebuild['binaries'])
for row in json.loads((runtime / 'platform-source.lock.json').read_text())['firstPartyFiles']:
    assert sha(FROZEN / row['path']) == row['digest'], row['path']
for binary, name in [('ops-api', 'platform-api'), ('ops-worker', 'platform-worker')]:
    context = BASE / (name + '-context')
    context.mkdir(exist_ok=True)
    shutil.copyfile(runtime / binary, context / 'ops-process')
    notices = context / 'runtime-notices'
    notices.mkdir(exist_ok=True)
    prepare.first_party_notices(runtime / binary, notices / 'FIRST-PARTY-NOTICES.txt')
    dockerfile = FROZEN / 'build/images/offline-runtime.Dockerfile'
    if name == 'platform-worker':
        prior_context = ROOT / 'artifacts/current-release/continuous-collection/worker-context'
        analyzer = prior_context / 'k8sgpt'
        assert sha(analyzer) == 'sha256:6f9152ff31d2692a14e880ae73c2fe35dbc2938560d2c55227f4b0c67409af53'
        shutil.copyfile(analyzer, context / 'k8sgpt')
        shutil.copytree(prior_context / 'runtime-notices/notices', notices / 'notices', dirs_exist_ok=True)
        dockerfile = FROZEN / 'build/images/offline-sp05-worker.Dockerfile'
    image = 'ops.local/ops-candidate-arm64/' + name + ':20261129'
    subprocess.run(['docker', 'build', '--network=none', '--pull=false', '--provenance=false', '--platform=linux/arm64',
                    '-f', str(dockerfile), '-t', image, str(context)], check=True)
    payload, _, _ = prepare.export(name, image)
    aggregate = OUT / (name + '-notices.txt')
    aggregate.write_text('\n'.join(str(p.relative_to(notices)) + '\n' + p.read_text(errors='replace')
                                  for p in sorted(notices.rglob('*')) if p.is_file()))
    update(name, payload, scan(name, payload, True), aggregate)

for name in ['ops-platform', 'ops-dependencies', 'ops-collection']:
    material = next(m for m in old['materials'] if m['name'] == name + '-chart')
    previous = Path(next(f['source'] for f in old['files'] if f['path'] == material['payloadRef']))
    files = {str(p.relative_to(FROZEN / 'deploy/charts')): p.read_bytes()
             for p in (FROZEN / 'deploy/charts' / name).rglob('*') if p.is_file()}
    with tarfile.open(previous) as archive:
        original = {m.name: archive.extractfile(m).read() for m in archive if m.isfile()}
    for path, data in original.items():
        if '/files/registry/recipes/' in path:
            recipe = ROOT / path.split('/files/registry/', 1)[1]
            assert recipe.read_bytes() == data, 'signed registry recipe changed: ' + path
            files[path] = data
    if files == original:
        continue
    payload = OUT / (name + '.tgz')
    with payload.open('wb') as stream, gzip.GzipFile(filename='', fileobj=stream, mode='wb', mtime=0) as compressed, tarfile.open(fileobj=compressed, mode='w') as archive:
        for path, data in sorted(files.items()):
            entry = tarfile.TarInfo(path)
            entry.mode, entry.size = 0o644, len(data)
            archive.addfile(entry, io.BytesIO(data))
    update(name + '-chart', payload, source_bom(name + '-chart', payload))

ctl = runtime / 'opsctl'
notices = OUT / 'opsctl-notices.txt'
prepare.first_party_notices(ctl, notices)
update('opsctl', ctl, scan('opsctl', ctl), notices)
source = runtime / 'platform-source.tar'
assert sha(source) == rebuild['platformSourceBundleSHA256']
update('opsctl-source', source, source_bom('opsctl-source', source), notices)

exported = {r['name']: r for r in json.loads((ROOT / 'docs/evidence/project-continuation-20261129/candidate-oci-export.json').read_text())}
catalog = {c['name']: c for c in yaml.safe_load((FROZEN / 'bundle/component-catalog.yaml').read_text())['components']}
holmes = catalog['holmesgpt']
assert holmes['digest'] == exported['holmesgpt']['imageDigest']
notices = OUT / 'holmesgpt-notices.txt'
text = (ROOT / holmes['specialLicenseADR']).read_text()
for row in holmes['fileLicenses']:
    path = ROOT / row['path']
    assert sha(path) == row['digest']
    text += '\n===== ' + row['path'] + ' / ' + row['license'] + ' =====\n' + path.read_text(errors='replace')
notices.write_text(text)
payload = Path(exported['holmesgpt']['path'])
assert sha(payload) == exported['holmesgpt']['materialDigest']
update('holmesgpt', payload, scan('holmesgpt', payload, True), notices)
source = BASE / 'investigator/python-runtime-source.tar'
assert sha(source) == holmes['correspondingSourceBundleSHA256']
update('holmesgpt-source', source, BASE / 'investigator/sbom.cdx.json', notices)

web = Path(exported['platform-web']['path'])
assert sha(web) == exported['platform-web']['materialDigest']
update('platform-web', web, scan('platform-web', web, True))
source = BASE / 'platform-web-source.tar'
assert sha(source) == json.loads((ROOT / 'docs/evidence/project-continuation-20261129/web-source-renewal.json').read_text())['sourceSHA256']
update('platform-web-source', source, source_bom('platform-web-source', source))

source = BASE / 'migration-source-arm64/runtime-go-source.tar'
admission = json.loads((FROZEN / 'third_party/admission/migration-tool-source.json').read_text())
assert sha(source) == admission['sourceBundleSHA256']
update('db-migrate-source', source, source_bom('db-migrate-source', source))

for row in spec['files']:
    path = Path(row['source'])
    assert path.is_file() and path.stat().st_size == row['size'] and sha(path) == row['digest'], row['path']
assert len({f['path'] for f in spec['files']}) == len(spec['files'])
(OUT / 'build-spec.json').write_text(json.dumps(spec, indent=2) + '\n')
changed = [m['name'] for m in spec['materials'] if m['digest'] != next(x['digest'] for x in old['materials'] if x['name'] == m['name'])]
record = dict(status='prepared', materials=len(spec['materials']), files=len(spec['files']),
              changedMaterials=changed, removedUnusedMaterials=['keycloak', 'keycloak-source'],
              humanIdentityMode='native', previousPayloadDigest=signed['payload']['digest'],
              activeReleaseModified=False, signed=False, installed=False,
              platformSourceDigest=rebuild['platformSourceBundleSHA256'])
evidence_name = 'candidate-material-delta.json' if OUT.name == 'materials' else OUT.name + '-material-delta.json'
(ROOT / 'docs/evidence/project-continuation-20261129' / evidence_name).write_text(json.dumps(record, indent=2) + '\n')
print(json.dumps(record))
