#!/usr/bin/env python3
"""Read archived facts through the real scoped API and match exact S3 versions."""
import datetime
import hashlib
import importlib.util
import json
from pathlib import Path
import socket
import subprocess
import sys
import time
import boto3
from botocore.config import Config

E = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location('native_api', E / 'native-api.py')
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
label = sys.argv[1]
assert label in ('before', 'after')
owner = json.loads((m.p / 'owner.json').read_text())
previous = json.loads((E / 'protected-evidence-before.json').read_text()) if label == 'after' else None
results = []
with m.API() as api:
    api.session()
    if previous:
        ids = [fact['evidenceId'] for fact in previous['facts']]
    else:
        findings = api.call('GET', '/api/v1/findings?clusterUid=' + owner['clusterUID'])['data']
        ids = list(dict.fromkeys(ref for f in findings if f['namespace'] == 'ops-system' for ref in f['evidenceRefs']))[:3]
    assert ids, 'no actual scoped finding evidence'
    for evidence_id in ids:
        reply = api.call('GET', '/api/v1/evidence/' + evidence_id)
        item = reply['data']
        assert item['replayState'] == 'archived_verified' and reply['meta']['freshness'] == 'archived'
        assert item['tenantId'] == api.session()['tenantId'] and '/'+owner['clusterUID']+'/' in item['resourceCanonicalId']
        assert item['archiveRef'] and item['factSlice']
        fact = dict(evidenceId=evidence_id, archiveRef=item['archiveRef'], contentDigest=item['contentDigest'], replayState=item['replayState'], nativeAuthenticatedRead=True)
        if previous:
            original = next(f for f in previous['facts'] if f['evidenceId'] == evidence_id)
            assert fact == original, 'archived identity or digest changed'
        results.append(fact)

host = 'ops-seaweedfs-s3.ops-system.svc.cluster.local'
forward = subprocess.Popen(['kubectl', '--context', 'kind-' + owner['name'], '-n', 'ops-system', 'port-forward', 'svc/ops-seaweedfs-s3', '28334:8333'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
original = socket.getaddrinfo
try:
    for _ in range(100):
        try:
            socket.create_connection(('127.0.0.1', 28334), 1).close()
            break
        except OSError:
            time.sleep(.2)
    socket.getaddrinfo = lambda name, *args, **kwargs: original('127.0.0.1' if name == host else name, *args, **kwargs)
    credential = json.loads((m.p / 'archive-bootstrap-private.json').read_text())
    client = boto3.client('s3', endpoint_url='https://' + host + ':28334', aws_access_key_id=credential['accessKey'], aws_secret_access_key=credential['secretKey'], region_name='us-east-1', verify=str(m.p / 'archive-ca.pem'), config=Config(proxies={}, s3={'addressing_style': 'path'}, connect_timeout=5, read_timeout=20))
    objects = []
    for fact in results:
        ref = fact['archiveRef']
        obj = ref['object']
        args = dict(Bucket='ops-owned-acceptance', Key=obj['key'], VersionId=obj['versionId'])
        body = client.get_object(**args)['Body'].read()
        digest = 'sha256:' + hashlib.sha256(body).hexdigest()
        assert digest == obj['digest'] == ref['ciphertextDigest'] and len(body) == obj['size']
        retention = client.get_object_retention(**args)['Retention']
        assert retention['Mode'] == 'COMPLIANCE'
        assert retention['RetainUntilDate'] >= datetime.datetime.fromisoformat(obj['retainUntil'].replace('Z', '+00:00'))
        objects.append(dict(evidenceId=fact['evidenceId'], versionId=obj['versionId'], size=len(body), ciphertextSHA256=digest, mode=retention['Mode'], retainUntil=retention['RetainUntilDate'].isoformat()))
    record = dict(status='passed', capturedAt=datetime.datetime.now(datetime.timezone.utc).isoformat(), clusterUID=owner['clusterUID'], facts=results, exactObjectObservations=objects, tlsValidated=True, samePriorFacts=bool(previous), scope='real scoped native read/decryption followed by independent exact-version ciphertext and COMPLIANCE checks')
    (E / ('protected-evidence-' + label + '.json')).write_text(json.dumps(record, indent=2) + '\n')
    print('Real scoped protected facts and exact retained object versions:', len(results), label)
finally:
    socket.getaddrinfo = original
    forward.terminate()
    forward.wait(timeout=10)
