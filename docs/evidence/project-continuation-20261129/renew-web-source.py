#!/usr/bin/env python3
"""Renew first-party Web source while preserving signed upstream input bytes."""
import hashlib
import json
from pathlib import Path
import subprocess
import tarfile

ROOT = Path.cwd()
OUT = ROOT / 'artifacts/current-release/project-advance-20261129'
spec = json.loads((ROOT / 'artifacts/current-release/final-inputs/build-spec.json').read_text())
row = next(f for f in spec['files'] if f['path'] == 'sources/platform-web-source.tar')
previous = Path(row['source'])


def sha(path):
    with path.open('rb') as stream:
        return 'sha256:' + hashlib.file_digest(stream, 'sha256').hexdigest()


assert sha(previous) == row['digest'], 'previous source must match signed release inventory'
paths = subprocess.check_output(['git', 'ls-files', '--cached', '--others', '--exclude-standard', '--',
                                 'web', 'build/images/web']).decode().splitlines()
paths = [p for p in paths if Path(p).is_file() and not any(x in Path(p).parts for x in ('node_modules', 'dist'))
         and not p.endswith('.tsbuildinfo')]
target = OUT / 'platform-web-source.tar'
kept = []
with tarfile.open(previous) as src, tarfile.open(target, 'w') as dst:
    for member in src:
        if member.name.startswith(('third_party/', 'upstream-sources/')):
            dst.addfile(member, src.extractfile(member) if member.isfile() else None)
            if member.isfile():
                kept.append(member.name)
    assert kept, 'authenticated upstream sources required'
    for path in sorted(set(paths)):
        dst.add(ROOT / path, arcname=path, recursive=False)
    for path in sorted((ROOT / 'web/dist').rglob('*')):
        if path.is_file():
            dst.add(path, arcname='built-web-dist/' + str(path.relative_to(ROOT / 'web/dist')), recursive=False)
    dst.add(OUT / 'web-context/runtime-root', arcname='runtime-root')
    dst.add(OUT / 'web-context/runtime-files.json', arcname='runtime-files.json')
    for path in ('scripts/prepare-web-runtime.py', 'scripts/test_prepare_web_runtime.py'):
        dst.add(ROOT / path, arcname='build/' + Path(path).name)
    dst.add(ROOT / 'api/openapi/platform-v1.yaml', arcname='api/openapi/platform-v1.yaml')
with tarfile.open(previous) as src, tarfile.open(target) as dst:
    for name in kept:
        assert src.extractfile(name).read() == dst.extractfile(name).read(), name
record = dict(sourceSHA256=sha(target), webInputFiles=len(paths), unchangedUpstreamFiles=len(kept),
              upstreamSourceSHA256=row['digest'], upstreamBytesCompared=True,
              distSHA256=sha(ROOT / 'web/dist/index.html'),
              releaseScope='native static runtime smoke only; full page visual acceptance separate')
(ROOT / 'docs/evidence/project-continuation-20261129/web-source-renewal.json').write_text(json.dumps(record, indent=2) + '\n')
print(json.dumps(record))
