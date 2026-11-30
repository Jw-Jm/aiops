#!/usr/bin/env python3
"""Bind each shipped artifact, notice, SBOM and source link to the final manifest."""
import hashlib
import json
from pathlib import Path
import shutil
import tarfile

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/project-continuation-20261129'
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
manifest = json.loads((BASE / 'bundle/bundle.lock.json').read_text())
spec = json.loads((BASE / 'materials/build-spec.json').read_text())
proof = json.loads((E / 'candidate-native-bundle-verification.json').read_text())
assert proof['signatureVerified'] and proof['payloadDigest'] == manifest['payload']['digest']
path = E / 'release-material-source-map.json'
old = json.loads(path.read_text())
old_rows = {row['name']: row for row in old['materials']}
if old['payloadDigest'] != manifest['payload']['digest']:
    shutil.copy2(path, E / 'candidate-attempt-04-archive-preparation/release-material-source-map.json')
files = {f['path']: f for f in manifest['payload']['files']}
local = {f['path']: Path(f['source']) for f in spec['files']}
assert set(files) == set(local)
for name, file in local.items():
    with file.open('rb') as stream:
        assert 'sha256:' + hashlib.file_digest(stream, 'sha256').hexdigest() == files[name]['digest'], name
names = {material['name'] for material in manifest['materials']}
assert names == set(old_rows)
rows, used = [], set()
for material in manifest['materials']:
    row = {**old_rows[material['name']], **material}
    row['references'] = {key: files[material[key]]['digest'] for key in ['payloadRef', 'sbomRef', 'licenseRef']}
    used.update(material[key] for key in row['references'])
    assert all(name in names for name in row.get('correspondingSourceMaterials', []))
    if material['kind'] == 'container-image':
        with tarfile.open(local[material['payloadRef']]) as archive:
            def read(digest):
                raw = archive.extractfile('blobs/sha256/' + digest.split(':')[1]).read()
                assert 'sha256:' + hashlib.sha256(raw).hexdigest() == digest
                return json.loads(raw)
            descriptors = json.load(archive.extractfile('index.json'))['manifests']
            assert len(descriptors) == 1
            reference = descriptors[0]['annotations']['org.opencontainers.image.ref.name']
            assert '@sha256:' in reference and reference.rsplit('@', 1)[1] == descriptors[0]['digest']
            row['immutableImageReference'] = reference
            row['imageReferenceDigest'] = descriptors[0]['digest']
            while len(descriptors) == 1 and 'manifests' in read(descriptors[0]['digest']):
                descriptors = [d for d in read(descriptors[0]['digest'])['manifests'] if d.get('platform') == {'architecture': 'arm64', 'os': 'linux'}]
            assert len(descriptors) == 1
            image = read(descriptors[0]['digest'])
            config = read(image['config']['digest'])
            assert config['architecture'] == 'arm64' and config['os'] == 'linux'
            row['nativeImageDescriptor'] = descriptors[0]['digest']
            row['nativeImageConfigurationDigest'] = image['config']['digest']
    rows.append(row)
assert used == set(files), 'unreferenced file or undeclared material reference'
result = dict(payloadDigest=manifest['payload']['digest'], architecture=manifest['architecture'], materials=rows,
              declaredFiles=len(files), unreferencedFiles=len(set(files)-used),
              platformSourceDigest=json.loads((BASE / 'runtime-final-arm64/offline-rebuild.json').read_text())['platformSourceBundleSHA256'],
              scope='artifact/material/source/notice mapping only; not formal requirement-to-task equivalence or full component acceptance')
path.write_text(json.dumps(result, indent=2) + '\n')
print('Final source/material map verified:', len(rows), 'materials;', len(files), 'files; zero orphans')
