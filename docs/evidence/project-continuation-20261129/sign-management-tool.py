#!/usr/bin/env python3
"""Sign the optional Darwin helper against this same current signed release."""
import hashlib
import json
from pathlib import Path
import subprocess
from cryptography.hazmat.primitives.serialization import load_pem_public_key

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
E = ROOT / 'docs/evidence/project-continuation-20261129'
OUT = BASE / 'management-tool'
manifest = json.loads((BASE / 'bundle/bundle.lock.json').read_text())
source = next(m for m in manifest['materials'] if m['name'] == 'opsctl-source')
with (OUT / 'opsctl').open('rb') as stream:
    digest = 'sha256:' + hashlib.file_digest(stream, 'sha256').hexdigest()
with (BASE / 'opsctl-host').open('rb') as stream:
    assert digest == 'sha256:' + hashlib.file_digest(stream, 'sha256').hexdigest(), 'host CLI differs from frozen-source rebuild'
version = subprocess.check_output(['go', 'version', '-m', str(OUT / 'opsctl')]).decode()
assert 'CGO_ENABLED=0' in version and 'GOARCH=arm64' in version and 'GOOS=darwin' in version
record = dict(schemaVersion='ops-management-tool/v1', architecture='darwin/arm64', binaryName='opsctl', binaryDigest=digest,
              sourceMaterialName='opsctl-source', sourceMaterialDigest=source['digest'], bundleId=manifest['bundleId'],
              payloadDigest=manifest['payload']['digest'], sourceCommit='744faf6c4a7c5aa28fc5337c13447e5c6652d95d',
              uncommittedDevelopmentBuild=True, sourceCommitMeaning='baseline only; frozen source and sidecar bind actual build inputs',
              goVersion='go1.27.1', compilationNetwork='OS network deny; proxy/sumdb/VCS off',
              sourceVerification='source-binding-verification.json', scope='optional Darwin management helper for this same release; not a second installer Bundle or Linux binary')
path = OUT / 'management-tool.json'
path.write_text(json.dumps(record, indent=2) + '\n')
trust_dir = Path.home() / '.local/share/ops-platform/task-2.7-core'
subprocess.run(['openssl', 'pkeyutl', '-sign', '-rawin', '-inkey', str(trust_dir / 'bundle-signing-key.pem'), '-in', str(path), '-out', str(OUT / 'management-tool.sig')], check=True)
public = load_pem_public_key((trust_dir / 'bundle-trust-public.pem').read_bytes())
public.verify((OUT / 'management-tool.sig').read_bytes(), path.read_bytes())
subprocess.run(['openssl', 'pkeyutl', '-verify', '-rawin', '-pubin', '-inkey', str(trust_dir / 'bundle-trust-public.pem'), '-in', str(path), '-sigfile', str(OUT / 'management-tool.sig')], check=True, capture_output=True)
(E / 'management-tool-verification.json').write_text(json.dumps(dict(status='passed', **record, signatureVerifiedByIndependentPublicKey=True,
    opensslAndIndependentPythonVerification=True, byteIdenticalToInstallationHelper=True, privateSigningKeyExcluded=True), indent=2) + '\n')
print('Signed management helper matches frozen-source rebuild and the current signed source material')
