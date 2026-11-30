#!/usr/bin/env python3
"""Verify the complete signed candidate with its delivered nonroot ARM64 CLI."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
E = ROOT / 'docs/evidence/project-continuation-20261129'
trust = Path.home() / '.local/share/ops-platform/task-2.7-core/bundle-trust-public.pem'
shutil.copy2(BASE / 'runtime-final-arm64/opsctl', BASE / 'bundle/opsctl')
manifest = json.loads((BASE / 'bundle/bundle.lock.json').read_text())
material = next(m for m in manifest['materials'] if m['name'] == 'opsctl')
with (BASE / 'bundle/opsctl').open('rb') as source:
    assert 'sha256:' + hashlib.file_digest(source, 'sha256').hexdigest() == material['digest']
with tempfile.TemporaryDirectory(prefix='ops-candidate-verify-') as temp:
    os.chmod(temp, 0o777)
    args = ['docker', 'run', '--rm', '--pull=never', '--platform', 'linux/arm64', '--network', 'none',
            '--read-only', '--user', '65532:65532', '--cap-drop', 'ALL', '--security-opt', 'no-new-privileges',
            '--memory', '2g', '--cpus', '2', '-e', 'TMPDIR=/scratch', '-e', 'GOMAXPROCS=2', '-e', 'GOMEMLIMIT=1GiB',
            '-v', str(BASE / 'bundle') + ':/bundle:ro', '-v', str(trust) + ':/trust.pem:ro', '-v', temp + ':/scratch',
            '--entrypoint', '/bundle/opsctl', 'python@sha256:f77ac9e44ae96ef2c90b8053ea08c31f8be030f824196b0ae4db6d462c84e51f',
            'bundle', 'verify', '--manifest', '/bundle/bundle.lock.json', '--signature', '/bundle/bundle.lock.sig',
            '--payload', '/bundle/payload.tar.zst', '--key', '/trust.pem']
    with (E / 'candidate-native-verification.stderr').open('wb') as error:
        result = subprocess.run(args, stdout=subprocess.PIPE, stderr=error, timeout=900)
    assert result.returncode == 0, 'native verification failed; stderr retained'
    report = json.loads(result.stdout)
    assert report['signatureVerified'] and report['payloadFilesVerified'] == len(manifest['payload']['files'])
    assert report['payloadDigest'] == manifest['payload']['digest']
    (E / 'candidate-native-bundle-verification.json').write_text(json.dumps(report, indent=2) + '\n')
    assert not list(Path(temp).iterdir()), 'installer must remove its extraction scratch'
(E / 'candidate-native-verification-isolation.json').write_text(json.dumps(dict(architecture='linux/arm64', network='none',
    runtime='read-only nonroot65532 no capabilities', publicKeyOrigin='independent operator trust outside repository and package',
    scratchRemoved=True, activeReleaseModified=False), indent=2) + '\n')
print(json.dumps(report))
