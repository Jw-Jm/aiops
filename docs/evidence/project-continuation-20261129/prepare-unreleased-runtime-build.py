#!/usr/bin/env python3
"""Freeze the verified transport fix for an offline build, without producing another installer."""
import hashlib
import json
from pathlib import Path
import shutil

ROOT = Path.cwd()
E = ROOT/'docs/evidence/project-continuation-20261129'
BASE = ROOT/'artifacts/current-release/project-advance-20261129'
old = BASE/'build-source-final'
new = BASE/'build-source-transport-fix'
assert not new.exists()
fix = json.loads((E/'workload-transport-fix.json').read_text())
for row in fix['sources']:
    assert 'sha256:'+hashlib.sha256((ROOT/row['path']).read_bytes()).hexdigest() == row['sha256']
shutil.copytree(old,new)
for path in new.rglob('*'):
    if path.is_file():
        current = ROOT/path.relative_to(new)
        assert current.is_file()
        shutil.copy2(current,path)
for name in ['internal/app/workload_transport.go','internal/app/workload_transport_test.go']:
    shutil.copy2(ROOT/name,new/name)
files = {str(path.relative_to(new)):'sha256:'+hashlib.sha256(path.read_bytes()).hexdigest() for path in sorted(new.rglob('*')) if path.is_file()}
assert len(files) == 11797
manifest = 'sha256:'+hashlib.sha256(json.dumps(files,sort_keys=True,separators=(',',':')).encode()).hexdigest()
(E/'transport-runtime-freeze.json').write_text(json.dumps(dict(files=len(files),manifestSHA256=manifest,
    reason='unreleased verified workload transport pool rotation; not another installer package',
    currentProductionSourceMatched=True,signedPackageProduced=False),indent=2)+'\n')
spec = json.loads((BASE/'materials/build-spec.json').read_text())
material = next(row for row in spec['materials'] if row['name']=='opa-sdk-source')
source = next(row['source'] for row in spec['files'] if row['path']==material['payloadRef'])
assert Path(source).is_file()
(BASE/'unreleased-runtime-build-input.json').write_text(json.dumps(dict(sourceArchive=source,frozenSource=str(new),output=str(BASE/'runtime-transport-fix-arm64')),indent=2)+'\n')
print('Current verified source frozen for offline runtime build:',len(files),'files')
