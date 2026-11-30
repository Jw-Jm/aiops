#!/usr/bin/env python3
"""Bounded restart acceptance for the dedicated target, preserving real counters."""
import base64
import datetime
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
E = ROOT / 'docs/evidence/project-continuation-20261129/final-recovery'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
owner = json.loads((P / 'owner.json').read_text())
CTX = 'kind-' + owner['name']
ENV = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
assert json.loads((E / 'scoped-native-authority.json').read_text())['status'] == 'passed'
assert json.loads(subprocess.check_output(['docker', 'inspect', owner['nodeContainerID']]))[0]['Config']['Labels']['io.x-k8s.kind.cluster'] == owner['name']
manifest = json.loads((BASE / 'bundle/bundle.lock.json').read_text())
report = dict(status='running', payloadDigest=manifest['payload']['digest'], clusterUID=owner['clusterUID'],
              scope='owned kind target only; not host reboot, main environment or production HA', cases=[])


def read(*args):
    return json.loads(subprocess.check_output(['kubectl', '--context', CTX, *args, '-o', 'json'], env=ENV, stderr=subprocess.DEVNULL, timeout=10))


def pods():
    values = read('-n', 'ops-system', 'get', 'pods')['items']
    assert len(values) == 12, 'remove the finite installation canary first'
    assert all(p['status']['phase'] == 'Running' and p['status'].get('containerStatuses') and all(c['ready'] for c in p['status']['containerStatuses']) for p in values)
    return values


def identity():
    namespace = read('get', 'namespace', 'ops-system')
    target_node = read('get', 'node', owner['name']+'-control-plane')
    key = read('-n', 'ops-system', 'get', 'secret', 'ops-openbao-auto-unseal')
    license = read('-n', 'ops-system', 'get', 'configmap', 'ops-platform-license')
    claims = read('-n', 'ops-system', 'get', 'pvc')['items']
    return dict(nodeUID=target_node['metadata']['uid'], nodeSystemUUID=target_node['status']['nodeInfo']['systemUUID'], namespaceUID=namespace['metadata']['uid'], installationID=namespace['metadata']['labels']['ops.platform.io/installation-id'],
                keySecretUID=key['metadata']['uid'], keyID=base64.b64decode(key['data']['keyId']).decode(),
                licenseUID=license['metadata']['uid'], licenseSHA256=hashlib.sha256(license['data']['license'].encode()).hexdigest(),
                claimUIDs=sorted(c['metadata']['uid'] for c in claims), volumes=sorted(c['spec']['volumeName'] for c in claims))


def counts(values):
    return {p['metadata']['uid']: {c['name']: c['restartCount'] for c in p['status']['containerStatuses']} for p in values}


def save():
    (E / 'owned-restart-acceptance.json').write_text(json.dumps(report, indent=2) + '\n')


initial = identity()
assert len(initial['claimUIDs']) == 6
for case in ['OpenBao Pod replacement', 'API Worker Web rollout', 'owned cluster container restart']:
    before = pods()
    started = time.monotonic()
    record = dict(case=case, startedAt=datetime.datetime.now(datetime.timezone.utc).isoformat(), status='running')
    report['cases'].append(record)
    save()
    if case == 'OpenBao Pod replacement':
        pod = next(p for p in before if p['metadata']['name'] == 'ops-openbao-0')
        options = dict(apiVersion='v1', kind='DeleteOptions', preconditions=dict(uid=pod['metadata']['uid']))
        with tempfile.NamedTemporaryFile(mode='w', suffix='.json', prefix='ops-owned-restart-') as file:
            json.dump(options, file)
            file.flush()
            subprocess.run(['kubectl', '--context', CTX, 'delete', '--raw=/api/v1/namespaces/ops-system/pods/ops-openbao-0', '-f', file.name], env=ENV, capture_output=True, check=True)
    elif case == 'API Worker Web rollout':
        subprocess.run(['kubectl', '--context', CTX, '-n', 'ops-system', 'rollout', 'restart', 'deployment/ops-api', 'deployment/ops-worker', 'deployment/ops-web'], env=ENV, capture_output=True, check=True)
    else:
        subprocess.run(['docker', 'restart', owner['nodeContainerID']], capture_output=True, check=True, timeout=90)
        # Node firewall state is explicitly restored before positive data probes.
        subprocess.run(['python3', str(E / 'restore-owned-egress.py')], cwd=ROOT, check=True, capture_output=True)
    deadline = started + 300
    while time.monotonic() < deadline:
        try:
            current = pods()
            if case == 'OpenBao Pod replacement':
                assert next(p for p in current if p['metadata']['name'] == 'ops-openbao-0')['metadata']['uid'] != pod['metadata']['uid']
            if case == 'API Worker Web rollout':
                old = {p['metadata']['uid'] for p in before if p['metadata']['name'].startswith(('ops-api-', 'ops-worker-', 'ops-web-'))}
                assert not old.intersection(p['metadata']['uid'] for p in current)
            break
        except (AssertionError, subprocess.SubprocessError, ValueError, KeyError):
            time.sleep(2)
    else:
        raise AssertionError('owned restart did not recover within bounded window')
    if case == 'OpenBao Pod replacement':
        prior_others = {p['metadata']['uid']: counts([p])[p['metadata']['uid']] for p in before if p['metadata']['name'] != 'ops-openbao-0'}
        after_others = {p['metadata']['uid']: counts([p])[p['metadata']['uid']] for p in current if p['metadata']['name'] != 'ops-openbao-0'}
        assert after_others == prior_others, 'Bao-only recovery must not rely on Worker or other service restart'
        record['otherPodUIDsAndRestartCountsUnchanged'] = True
    record['podsReadyObservedWithinSeconds'] = round(time.monotonic() - started, 3)
    save()
    assert identity() == initial
    result = subprocess.run([str(BASE / 'opsctl-host'), 'openbao', 'status', '--profile', str(BASE / 'profile-observed.yaml'), '--ca-file', str(P / 'openbao-ca.pem'), '--bundle-dir', str(BASE / 'bundle')], env=ENV, cwd=P / 'installer-source', capture_output=True, check=True, timeout=45)
    status = json.loads(result.stdout)
    assert status['initialized'] and not status['sealed']
    module_spec = importlib.util.spec_from_file_location('read_api', E / 'api-read.py')
    module = importlib.util.module_from_spec(module_spec)
    module_spec.loader.exec_module(module)
    while time.monotonic() < deadline:
        try:
            with module.API() as api:
                session = api.session()
                assert session['loginName'] == 'ops-admin'
                assert api.call('GET', '/api/v1/license/status')['data']['status'] == 'ACTIVE'
                capability = api.call('GET', '/api/v1/capabilities?clusterUid=' + owner['clusterUID'])['data']
                assert capability['apiReady'] and capability['graphReady'] and not capability['sourceDegraded']
            break
        except (AssertionError, OSError, subprocess.SubprocessError):
            time.sleep(2)
    else:
        raise AssertionError('owned business reads did not recover within bounded window')
    record['businessReadyObservedWithinSeconds'] = round(time.monotonic() - started, 3)
    save()
    baseline = counts(pods())
    stable = time.monotonic()
    while time.monotonic() - stable < 300:
        time.sleep(10)
        assert counts(pods()) == baseline, 'unexpected additional restart during stability observation'
    record.update(status='passed', initialized=True, sealed=False, manualUnsealCalls=0,
                  sameLicenseKeyStorageAndNamespaceIdentities=True, priorNativeSessionStillValid=True,
                  apiAndGraphReady=True, sourceDegraded=False,
                  observedStableSeconds=round(time.monotonic() - stable, 3), restartCounts=baseline)
    save()
report.update(status='passed', finalIdentity=initial)
save()
print('Three owned restart cases passed with automatic unseal, identity/session preservation and five-minute stability each')
