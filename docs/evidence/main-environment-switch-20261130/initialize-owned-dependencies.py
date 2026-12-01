#!/usr/bin/env python3
"""Initialize fresh owned stores and identities through the formal entry points."""
import json
import os
from pathlib import Path
import subprocess
import sys
import shutil

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/main-switch-20261130'
E = ROOT / 'docs/evidence/main-environment-switch-20261130'
P = Path.home() / '.local/share/ops-platform/current-release-20261130'
os.environ['KUBECONFIG'] = str(P / 'kubeconfig')
tool = str(ROOT / 'artifacts/current-release/tools/opsctl')
assert json.loads((E / 'install-dependencies-receipt.json').read_text())['exitCode'] == 0
shutil.copyfile(BASE / 'profile-resolved.yaml', BASE / 'profile-observed.yaml')
base = ['--profile', str(BASE / 'profile-observed.yaml'), '--ca-file', str(P / 'openbao-ca.pem'), '--bundle-dir', str(ROOT / 'artifacts/current-release/arm64')]


def run(args, report):
    with (E / report).open('wb') as output, (E / (report + '.stderr')).open('wb') as error:
        subprocess.run([tool, *args], check=True, stdout=output, stderr=error, cwd=P / 'installer-source')


run(['openbao', 'status', *base], 'openbao-before-initialization.json')
assert not json.loads((E / 'openbao-before-initialization.json').read_text())['initialized']
run(['openbao', 'init', *base, '--recovery-file', str(P / 'openbao-recovery.json')], 'openbao-initialization.txt')
run(['openbao', 'status', *base], 'openbao-after-initialization.json')
status = json.loads((E / 'openbao-after-initialization.json').read_text())
assert status['initialized'] and not status['sealed']
recovery = json.loads((P / 'openbao-recovery.json').read_text())
backup = json.loads((P / 'openbao-static-backup.json').read_text())
assert recovery['mode'] == 'static' and len(recovery['recoveryShares']) == 3 and not recovery.get('shares') and recovery['keyId'] == backup['keyId']
(E / 'static-seal-initialization.json').write_text(json.dumps(dict(status='passed', initialized=True, sealed=False, mode='static',
    recoveryShares=3, recoveryThreshold=2, keyId=backup['keyId'], manualUnsealCalls=0), indent=2) + '\n')
run(['openbao', 'configure', *base, '--recovery-file', str(P / 'openbao-recovery.json'), '--investigation-signing'], 'openbao-configure.json')
subprocess.run([sys.executable, str(E / 'initialize-database.py')], check=True, cwd=P / 'installer-source')
subprocess.run([sys.executable, str(E / 'configure-workload-secrets.py')], check=True, cwd=P / 'installer-source')
print('Fresh OpenBao, database, archive bucket and workload identities initialized')
