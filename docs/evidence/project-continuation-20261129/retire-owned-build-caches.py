#!/usr/bin/env python3
"""Retire this run's superseded build caches, keeping all current input files."""
import datetime
import json
from pathlib import Path
import shutil

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/project-continuation-20261129'
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
assert json.loads((E / 'final-runtime-freeze-v5.json').read_text())['files'] == 11795
spec = json.loads((BASE / 'materials/build-spec.json').read_text())
inputs = [Path(row['source']).resolve() for row in spec['files']]
assert len(inputs) == 102 and all(path.is_file() for path in inputs)
names = ['build-source', 'build-source-pre-keycloak-fix', 'build-source-pre-archive-recovery',
         'runtime-arm64', 'runtime-pre-keycloak-fix', 'runtime-pre-storage-reset-fix',
         'runtime-v2-without-installer-profiles', 'runtime-pre-archive-recovery']
retired = []
for name in names:
    directory = BASE / name
    assert directory.parent == BASE and not directory.is_symlink()
    assert not any(path.is_relative_to(directory.resolve()) for path in inputs), name
    if not directory.exists():
        continue
    assert directory.is_dir()
    size = sum(path.stat().st_size for path in directory.rglob('*') if path.is_file())
    retired.append(dict(path=str(directory.relative_to(ROOT)), bytes=size))
    shutil.rmtree(directory)
assert all(path.is_file() for path in inputs)
assert (BASE / 'build-source-final').is_dir() and (BASE / 'runtime-final-arm64').is_dir()
assert (BASE / 'bundle/payload.tar.zst').is_file()
(E / 'owned-build-cache-retirement.json').write_text(json.dumps(dict(
    status='passed', at=datetime.datetime.now(datetime.timezone.utc).isoformat(),
    retired=retired, retiredBytes=sum(item['bytes'] for item in retired),
    currentBuildInputFilesRetained=len(inputs), frozenCurrentBuildRetained=True,
    clusterWrites=0, protectedStorageRemoved=False,
    scope='only explicitly named superseded caches created under this run; no shared cache, current inputs or archive storage removed'), indent=2) + '\n')
print('Retired superseded owned caches:', len(retired), '; current material inputs retained:', len(inputs))
