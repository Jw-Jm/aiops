#!/usr/bin/env python3
"""Exercise the owned ARM64 static runtime without network egress or host ports."""
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import time
import uuid

ROOT = Path.cwd()
OUT = ROOT / 'docs/evidence/project-continuation-20261129'
name = 'ops-web-candidate-' + uuid.uuid4().hex[:12]
image = 'ops.local/ops-candidate-arm64/platform-web:20261129'
client = 'python@sha256:f77ac9e44ae96ef2c90b8053ea08c31f8be030f824196b0ae4db6d462c84e51f'


def run(*args):
    return subprocess.run(args, check=True, capture_output=True, text=True).stdout


result = {'status': 'failed', 'image': image, 'network': 'none', 'hostPorts': [],
          'scope': 'native static HTTP runtime; no browser or business-flow claim'}
try:
    with tempfile.TemporaryDirectory(prefix='ops-web-smoke-') as temp:
        conf = Path(temp) / 'default.conf'
        conf.write_text('server { listen 8080; server_name _; root /usr/share/nginx/html; location / { try_files $uri $uri/ /index.html; } }\n')
        run('docker', 'run', '-d', '--name', name, '--pull=never', '--platform', 'linux/arm64',
            '--network', 'none', '--read-only', '--cap-drop', 'ALL', '--security-opt', 'no-new-privileges',
            '--tmpfs', '/tmp:rw,nosuid,nodev,size=67108864,mode=1777',
            '-v', str(conf) + ':/etc/nginx/conf.d/default.conf:ro', image)
        for attempt in range(20):
            try:
                observed = run('docker', 'run', '--rm', '--pull=never', '--platform', 'linux/arm64',
                    '--network', 'container:' + name, '--read-only', '--cap-drop', 'ALL',
                    '--entrypoint', 'python', client, '-c', '''
import hashlib,json,platform,re,urllib.request
assert platform.machine()=='aarch64'
base='http://127.0.0.1:8080'
html=urllib.request.urlopen(base+'/access/models',timeout=3).read()
assert b'<div id="root">' in html
assets=re.findall(rb'(?:src|href)="(/assets/[^"<>]+)"',html)
assert assets
rows=[]
for asset in assets:
    response=urllib.request.urlopen(base+asset.decode(),timeout=3)
    data=response.read();assert data
    rows.append(dict(path=asset.decode(),sha256=hashlib.sha256(data).hexdigest(),size=len(data),contentType=response.headers.get('Content-Type')))
print(json.dumps(dict(architecture=platform.machine(),htmlSHA256=hashlib.sha256(html).hexdigest(),assets=rows)))
''')
                result.update(json.loads(observed), status='passed')
                break
            except subprocess.CalledProcessError:
                if attempt == 19:
                    raise
                time.sleep(0.2)
        result['imageIdentity'] = json.loads(run('docker', 'image', 'inspect', image))[0]['Id']
finally:
    subprocess.run(['docker', 'rm', '-f', name], capture_output=True)
    result['ownedContainerRemoved'] = name not in run('docker', 'ps', '-a', '--format', '{{.Names}}').splitlines()
    (OUT / 'web-native-smoke.json').write_text(json.dumps(result, indent=2) + '\n')
print(json.dumps(result))
