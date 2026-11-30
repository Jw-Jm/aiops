#!/usr/bin/env python3
"""Read exact protected object versions without changing their retention or data."""
import hashlib
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import time

import boto3
from botocore.config import Config

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/arm64-release-qualification-20261130'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-final'
ENV = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
label = sys.argv[1]
assert label in ('before', 'after', 'final')
host = 'ops-seaweedfs-s3.ops-system.svc.cluster.local'
forward = subprocess.Popen(['kubectl', '--context', 'kind-ops-qualification-20261130', '-n', 'ops-system', 'port-forward', 'svc/ops-seaweedfs-s3', '28333:8333'], env=ENV, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
original = socket.getaddrinfo
try:
    for _ in range(100):
        try:
            socket.create_connection(('127.0.0.1', 28333), 1).close()
            break
        except OSError:
            time.sleep(0.2)
    socket.getaddrinfo = lambda name, *args, **kwargs: original('127.0.0.1' if name == host else name, *args, **kwargs)
    credential = json.loads((P / 'archive-bootstrap-private.json').read_text())
    client = boto3.client('s3', endpoint_url='https://' + host + ':28333', aws_access_key_id=credential['accessKey'], aws_secret_access_key=credential['secretKey'], region_name='us-east-1', verify=str(P / 'archive-ca.pem'), config=Config(proxies={}, s3={'addressing_style': 'path'}, connect_timeout=5, read_timeout=20))
    bucket = 'ops-owned-acceptance'
    assert client.get_bucket_versioning(Bucket=bucket)['Status'] == 'Enabled'
    lock = client.get_object_lock_configuration(Bucket=bucket)['ObjectLockConfiguration']
    assert lock['ObjectLockEnabled'] == 'Enabled' and lock['Rule']['DefaultRetention']['Mode'] == 'COMPLIANCE'
    objects = []
    for page in client.get_paginator('list_object_versions').paginate(Bucket=bucket):
        objects += [dict(key=item['Key'], versionId=item['VersionId'], size=item['Size']) for item in page.get('Versions', [])]
    sample = None
    if objects:
        selected = sorted(objects, key=lambda item: (item['key'], item['versionId']))[0]
        result = client.get_object(Bucket=bucket, Key=selected['key'], VersionId=selected['versionId'])
        body = result['Body'].read()
        retained = client.get_object_retention(Bucket=bucket, Key=selected['key'], VersionId=selected['versionId'])['Retention']
        assert retained['Mode'] == 'COMPLIANCE'
        sample = dict(**selected, ciphertextSHA256='sha256:' + hashlib.sha256(body).hexdigest(), mode=retained['Mode'], retainUntil=retained['RetainUntilDate'].isoformat())
    record = dict(status='passed', bucketVersioning=True, complianceRetention=True, objectVersions=objects, sample=sample, tlsValidated=True, scope='read-only exact-version storage observation; platform decryption is a separate check')
    if label in ('after', 'final'):
        before = json.loads((E / 'owned-archive-before.json').read_text())
        assert {(v['key'], v['versionId'], v['size']) for v in before['objectVersions']} <= {(v['key'], v['versionId'], v['size']) for v in objects}
        if before['sample']:
            selected = before['sample']
            body = client.get_object(Bucket=bucket, Key=selected['key'], VersionId=selected['versionId'])['Body'].read()
            retained = client.get_object_retention(Bucket=bucket, Key=selected['key'], VersionId=selected['versionId'])['Retention']
            assert 'sha256:' + hashlib.sha256(body).hexdigest() == selected['ciphertextSHA256'] and retained['Mode'] == 'COMPLIANCE'
            assert retained['RetainUntilDate'].isoformat() == selected['retainUntil']
            record['preRestartExactVersionCiphertextAndRetentionUnchanged'] = True
    (E / ('owned-archive-' + label + '.json')).write_text(json.dumps(record, indent=2) + '\n')
    print('Protected archive versions:', len(objects), '; read-only snapshot:', label)
finally:
    socket.getaddrinfo = original
    forward.terminate()
    forward.wait(timeout=10)
