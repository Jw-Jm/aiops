#!/usr/bin/env python3
"""Align only the owned test node's serving certificate with declared cluster CA."""
import hashlib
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
name = owner['name'] + '-control-plane'
before = subprocess.check_output(['docker', 'exec', node, 'cat', '/var/lib/kubelet/pki/kubelet.crt'])
probe = ['docker', 'exec', node, 'openssl', 's_client', '-connect', '127.0.0.1:10250', '-servername', name,
         '-CAfile', '/etc/kubernetes/pki/ca.crt', '-verify_return_error', '-brief']
failed = subprocess.run(probe, input=b'', capture_output=True, timeout=10)
assert failed.returncode != 0, 'fixture no longer has the documented prerequisite mismatch'
(E / 'kubelet-original-trust-rejection.log').write_bytes(failed.stderr)
script = '''set -eu
task=$(mktemp -d /run/ops-owned-kubelet-cert.XXXXXX)
trap 'rm -rf "$task"' EXIT
openssl req -new -key /var/lib/kubelet/pki/kubelet.key -out "$task/request.csr" -subj /CN=NODE_NAME
cat > "$task/extensions" <<EOF
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth
subjectAltName=DNS:NODE_NAME
EOF
openssl x509 -req -in "$task/request.csr" -CA /etc/kubernetes/pki/ca.crt -CAkey /etc/kubernetes/pki/ca.key -set_serial "0x$(openssl rand -hex 16)" -out "$task/leaf.crt" -days 30 -extfile "$task/extensions"
openssl verify -CAfile /etc/kubernetes/pki/ca.crt "$task/leaf.crt"
cat "$task/leaf.crt" /etc/kubernetes/pki/ca.crt > /var/lib/kubelet/pki/kubelet.crt
chmod 0644 /var/lib/kubelet/pki/kubelet.crt
systemctl restart kubelet
'''.replace('NODE_NAME', name)
result = subprocess.run(['docker', 'exec', '-i', node, 'bash', '-se'], input=script.encode(), capture_output=True, check=True)
(E / 'kubelet-serving-certificate-alignment.log').write_bytes(result.stdout + result.stderr)
import time
for attempt in range(30):
    observed = subprocess.run(probe, input=b'', capture_output=True, timeout=10)
    if observed.returncode == 0:
        break
    time.sleep(0.5)
assert observed.returncode == 0
after = subprocess.check_output(['docker', 'exec', node, 'cat', '/var/lib/kubelet/pki/kubelet.crt'])
(E / 'kubelet-declared-trust-verification.log').write_bytes(observed.stderr)
(E / 'owned-kubelet-trust-alignment.json').write_text(json.dumps(dict(status='passed', clusterUID=owner['clusterUID'],
    beforeServingChainSHA256=hashlib.sha256(before).hexdigest(), afterServingChainSHA256=hashlib.sha256(after).hexdigest(),
    reason='kind initial kubelet serving CA differed from explicitly frozen collection CA; node administrator rotates only its serving leaf into that declared CA',
    certificateVerificationDisabled=False, businessConfigurationChanged=False, privateKeysNeverExported=True,
    scope='owned target infrastructure prerequisite repair, not platform runtime or main OrbStack change'), indent=2) + '\n')
print('Owned kubelet serving certificate now verifies under the declared CA; private keys remained on owned node')
