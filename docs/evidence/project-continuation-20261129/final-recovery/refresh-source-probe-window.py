#!/usr/bin/env python3
"""Refresh only the two observation timestamps explicitly excluded by checkpoints."""
import datetime
import json
import os
from pathlib import Path
import subprocess

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
owner = json.loads((P / 'owner.json').read_text())
env = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
raw = subprocess.check_output(['kubectl', '--context', 'kind-' + owner['name'], '-n', 'ops-system', 'logs', 'ops-offline-install-canary', '--timestamps', '--tail=1'], env=env).decode()
at = datetime.datetime.fromisoformat(raw.partition(' ')[0].replace('Z', '+00:00'))
now = datetime.datetime.now(datetime.timezone.utc)
assert datetime.timedelta(0) <= now - at <= datetime.timedelta(seconds=30)
path = BASE / 'business-values.json'
business = json.loads(path.read_text())
for source in business['sp04']['sources']:
    end = now if source['Name'] == 'victoriametrics' else at
    source['ScopeProbe'].update({'from': (end - datetime.timedelta(minutes=1)).isoformat(), 'to': (end + datetime.timedelta(seconds=1)).isoformat()})
path.write_text(json.dumps(business, indent=2) + '\n')
print('Only checkpoint-exempt observation timestamps refreshed from current native observations')
