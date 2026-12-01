#!/usr/bin/env python3
"""Check actual private values against public changes without printing values."""
import base64
import json
from pathlib import Path
import subprocess

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/main-environment-switch-20261130'
secrets = set()
fields = {'password', 'initialpassword', 'secret', 'secretkey', 'accesskey', 'privatekey', 'roottoken', 'recoveryshares', 'recoverycodes', 'cookie', 'token', 'clientsecret', 'apikey', 'accesskeyid', 'secretaccesskey', 'sessiontoken'}
def collect(value, sensitive=False):
    if isinstance(value, dict):
        for key, item in value.items():
            collect(item, sensitive or key.lower().replace('_', '').replace('-', '') in fields)
    elif isinstance(value, list):
        for item in value:
            collect(item, sensitive)
    elif isinstance(value, str):
        if sensitive and len(value) >= 16:
            secrets.add(value.encode())
            secrets.add(json.dumps(value)[1:-1].encode())
        if value.startswith(('{', '[')):
            try:
                collect(json.loads(value))
            except ValueError:
                pass
for name in ['current-release-20261124', 'current-release-20261130', 'acceptance-20261129-5h', 'acceptance-20261130-5h', 'acceptance-20261130-final']:
    private = Path.home() / '.local/share/ops-platform' / name
    if name == 'current-release-20261124' and not private.exists():
        assert json.loads((E / 'old-environment-retirement.json').read_text())['oldPrivateDirectoryRemoved'] is True
        continue
    assert private.is_dir()
    for line in ((private / 'kubeconfig').read_text().splitlines() if (private / 'kubeconfig').exists() else []):
        if line.strip().startswith('client-key-data:'):
            encoded = line.split(':', 1)[1].strip().strip('\"\'').encode()
            key = base64.b64decode(encoded, validate=True)
            assert b'PRIVATE KEY-----' in key
            secrets.update([encoded, key, key.strip()])
            secrets.update(part for part in key.splitlines() if len(part) > 32 and not part.startswith(b'-----'))
    for path in private.rglob('*'):
        if not path.is_file() or 'installer-source' in path.relative_to(private).parts:
            continue
        if path.suffix == '.json':
            try:
                value = json.loads(path.read_text())
                collect(value)
                if path.name == 'openbao-static-backup.json':
                    collect(value['key'], True)
            except (ValueError, UnicodeError):
                pass
        elif (path.name.startswith(('administrator-password', 'administrator-initial-password', 'registration-session', 'acceptance-read-session', 'scoped-operator-session')) or path.suffix in ('.key', '.lic', '.token') or ('token' in path.name and path.suffix not in ('.pem', '.crt', '.csr', '.yaml'))):
            raw = path.read_bytes()
            value = raw.strip()
            if len(value) >= 16:
                secrets.add(value)
                secrets.add(base64.b64encode(raw))
                if b'PRIVATE KEY-----' in raw:
                    secrets.add(json.dumps(value.decode())[1:-1].encode())
                    secrets.update(line for line in value.splitlines() if len(line)>32 and not line.startswith(b'-----'))
                if path.suffix == '.key' and b'-----BEGIN' not in raw:
                    secrets.add(raw)
                    secrets.add(raw.hex().encode())
        elif path.suffix == '.pem':
            value = path.read_bytes().strip()
            if b'PRIVATE KEY-----' in value:
                secrets.add(value)
                secrets.update(line for line in value.splitlines() if len(line) > 32 and not line.startswith(b'-----'))
paths = subprocess.check_output(['git', 'diff', 'HEAD', '--name-only', '-z']).decode().split('\0')
paths += subprocess.check_output(['git', 'ls-files', '--others', '--exclude-standard', '-z']).decode().split('\0')
paths += [str(p.relative_to(ROOT)) for p in E.rglob('*') if p.is_file() and '__pycache__' not in p.parts]
paths = sorted({p for p in paths if p and not p.startswith(('.claude/', '.codex/')) and p != 'CLAUDE.md' and (ROOT / p).is_file()})
matched = []
for name in paths:
    data = (ROOT / name).read_bytes()
    if any(value in data for value in secrets):
        matched.append(name)
report = dict(status='failed' if matched else 'passed', actualSecretRepresentationsCompared=len(secrets), publicChangedFiles=len(paths), matchedPaths=matched, privateValuesPrinted=False,
              scope='exact current private values versus public staged/unstaged tracked changes and selected untracked files; not a generic repository security audit')
(E / 'public-private-boundary.json').write_text(json.dumps(report, indent=2) + '\n')
assert not matched, 'private material matched public paths: ' + ', '.join(matched)
print('Actual private-value check passed; public files:', len(paths))
