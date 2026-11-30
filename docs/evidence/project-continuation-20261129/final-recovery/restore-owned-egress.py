#!/usr/bin/env python3
"""Restore only the explicitly owned target's node egress chains after restart."""
import ast
import datetime
import json
from pathlib import Path
import subprocess

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/project-continuation-20261129/final-recovery'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
owner = json.loads((P / 'owner.json').read_text())
node = owner['nodeContainerID']
actual = json.loads(subprocess.check_output(['docker', 'inspect', node]))[0]
assert actual['Config']['Labels']['io.x-k8s.kind.cluster'] == owner['name']
tree = ast.parse((E / 'prepare-isolated-target.py').read_text())
body = next(ast.literal_eval(n.value) for n in tree.body if isinstance(n, ast.Assign) and any(isinstance(a, ast.Name) and a.id == 'firewall' for a in n.targets))
for executable in ['iptables', 'ip6tables']:
    body = body.replace(executable + ' -N OPS_ACCEPTANCE_EGRESS', executable + ' -N OPS_ACCEPTANCE_EGRESS 2>/dev/null || ' + executable + ' -F OPS_ACCEPTANCE_EGRESS')
    for chain in ['OUTPUT', 'FORWARD']:
        body = body.replace(executable + ' -I ' + chain + ' 1 -j OPS_ACCEPTANCE_EGRESS', executable + ' -C ' + chain + ' -j OPS_ACCEPTANCE_EGRESS 2>/dev/null || ' + executable + ' -I ' + chain + ' 1 -j OPS_ACCEPTANCE_EGRESS')
subprocess.run(['docker', 'exec', '-i', node, 'bash', '-se'], input=body.encode(), capture_output=True, check=True)
probe = subprocess.run(['docker', 'exec', node, 'timeout', '3', 'bash', '-c', 'exec 3<>/dev/tcp/1.1.1.1/443'], capture_output=True)
assert probe.returncode != 0
(E / 'restart-egress-restoration.json').write_text(json.dumps(dict(status='passed', clusterUID=owner['clusterUID'],
    directPublic443RejectedAfterRestoration=True, capturedAt=datetime.datetime.now(datetime.timezone.utc).isoformat(),
    scope='does not assert continuous capture of firewall enforcement before this restoration'), indent=2) + '\n')
print('Owned IPv4/IPv6 node egress chains restored; public443 rejected')
