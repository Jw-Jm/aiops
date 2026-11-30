#!/usr/bin/env python3
"""Verify independent TLS, then operate only a dedicated browser profile."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import socket
import ssl
import subprocess
import time

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/project-continuation-20261129/final-recovery'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
owner = json.loads((P / 'owner.json').read_text())
env = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
forward = subprocess.Popen(['kubectl', '--context', 'kind-'+owner['name'], '-n', 'ops-system', 'port-forward', 'svc/ops-web', '31443:8443'], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
try:
    for _ in range(100):
        try:
            socket.create_connection(('127.0.0.1', 31443), 1).close()
            break
        except OSError:
            time.sleep(.2)
    context = ssl.create_default_context(cafile=str(P / 'web-ca.pem'))
    with context.wrap_socket(socket.create_connection(('127.0.0.1', 31443), 5), server_hostname='localhost') as conn:
        certificate = conn.getpeercert(binary_form=True)
        conn.sendall(b'GET /login HTTP/1.1\r\nHost: localhost:31443\r\nConnection: close\r\n\r\n')
        assert conn.recv(4096).startswith(b'HTTP/1.1 200')
    (E / 'web-tls-independent-verification.json').write_text(json.dumps(dict(status='passed', independentCAAndHostnameVerified=True,
        certificateSHA256='sha256:'+hashlib.sha256(certificate).hexdigest(), origin='https://localhost:31443'), indent=2)+'\n')
    subprocess.run(['node', str(E / 'browser-acceptance.mjs')], env=env, check=True, timeout=90)
finally:
    forward.terminate()
    forward.wait(timeout=10)
    profile = P / 'browser-profile'
    deadline = time.monotonic()+10
    while True:
        owned = [line for line in subprocess.check_output(['ps', '-axo', 'pid,command']).decode().splitlines() if str(profile) in line and 'Google Chrome' in line]
        if not owned:
            if profile.exists():
                shutil.rmtree(profile)
            break
        assert time.monotonic() < deadline, 'owned Chrome remains; profile retained'
        time.sleep(.2)
print('Independent web TLS and native browser login verified; owned browser profile removed')
