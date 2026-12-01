#!/usr/bin/env python3
"""Run an explicit formal installation phase only on the owned cluster."""
import datetime
import json
import os
from pathlib import Path
import subprocess
import sys

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/main-switch-20261130'
E = ROOT / 'docs/evidence/main-environment-switch-20261130'
P = Path.home() / '.local/share/ops-platform/current-release-20261130'
owner = json.loads((P / 'owner.json').read_text())
CTX = 'orbstack'
env = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig'), 'GOMAXPROCS': '2', 'GOMEMLIMIT': '1GiB'}
stage = sys.argv[1]
assert stage in ('bootstrap', 'dependencies', 'bootstrap-api', 'business')
actual = subprocess.check_output(['kubectl', '--context', CTX, 'get', 'namespace', 'kube-system', '-o', 'jsonpath={.metadata.uid}'], env=env).decode()
assert actual == owner['clusterUID']
tool = str(ROOT / 'artifacts/current-release/tools/opsctl')
trust = str(Path.home() / '.local/share/ops-platform/task-2.7-core/bundle-trust-public.pem')
if stage == 'bootstrap':
    check = subprocess.run([tool, 'environment', 'check', '--context', CTX, '--namespace', 'ops-system'], env=env, capture_output=True, check=True, cwd=P / 'installer-source')
    (E / 'environment-before-bootstrap.json').write_bytes(check.stdout)
    assert json.loads(check.stdout)['state'] == 'CLEAN'
    args = [tool, 'bootstrap', 'environment', '--config', str(P / 'environment.json'), '--secrets-file', str(P / 'dependency-secrets.json'),
            '--bundle', str(ROOT / 'artifacts/current-release/arm64'), '--key', trust, '--license-file', str(P / 'cluster.lic')]
else:
    args = [tool, 'install', '--profile', 'core', '--resolved', str(BASE / 'profile-resolved.yaml'),
            '--business-values', str(BASE / 'business-values.json'), '--bundle', str(ROOT / 'artifacts/current-release/arm64'), '--key', trust,
            '--license-file', str(P / 'cluster.lic'), '--offline', '--stage', stage]
    if stage == 'dependencies':
        args += ['--auto-unseal-backup', str(P / 'openbao-static-backup.json')]
    if stage == 'business':
        args += ['--registration-token-file', str(P / 'registration-session')]
start = datetime.datetime.now(datetime.timezone.utc).isoformat()
with (E / ('install-' + stage + '.json')).open('wb') as output, (E / ('install-' + stage + '.stderr')).open('wb') as error:
    result = subprocess.run(args, env=env, stdout=output, stderr=error, timeout=1200, cwd=P / 'installer-source')
record = dict(stage=stage, exitCode=result.returncode, startedAt=start, completedAt=datetime.datetime.now(datetime.timezone.utc).isoformat(),
              clusterUID=owner['clusterUID'], context=CTX, payloadDigest=json.loads((ROOT / 'artifacts/current-release/arm64/bundle.lock.json').read_text())['payload']['digest'],
              mainEnvironmentModified=True, workingDirectory='authenticated extracted installer source outside Git')
(E / ('install-' + stage + '-receipt.json')).write_text(json.dumps(record, indent=2) + '\n')
assert result.returncode == 0, 'formal stage failed; retained stdout/stderr'
print(json.dumps(record))
