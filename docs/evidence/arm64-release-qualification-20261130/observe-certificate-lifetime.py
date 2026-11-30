#!/usr/bin/env python3
"""Exercise real authenticated internal connections across normal leaf lifetimes."""
import datetime as dt
import hashlib
import http.client
import importlib.util
import json
import os
from pathlib import Path
import socket
import ssl
import subprocess
import threading
import time

from cryptography import x509

E = Path(__file__).resolve().parent
ROOT = E.parents[2]
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-final'
B = ROOT / 'artifacts/current-release/resume-20261130'
owner = json.loads((P / 'owner.json').read_text())
env = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
K = ['kubectl', '--context', 'kind-' + owner['name']]
tenant = json.loads((B / 'business-values.json').read_text())['humanAuth']['tenantId']
assert json.loads((E / 'owned-restart-acceptance.json').read_text())['status'] == 'passed'
assert json.loads((E / 'protected-evidence-after.json').read_text())['status'] == 'passed'
assert not (E / 'lifetime-samples.jsonl').exists(), 'do not replace an earlier observation'
spec = importlib.util.spec_from_file_location('lifetime_api', E / 'api-read.py')
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
source_spec = importlib.util.spec_from_file_location('lifetime_sources', E / 'native-sources.py')
source_module = importlib.util.module_from_spec(source_spec)
source_spec.loader.exec_module(source_module)
sources = None
last_metric = None


def now():
    return dt.datetime.now(dt.timezone.utc).isoformat()


def write(name, value):
    temp = E / (name + '.tmp')
    temp.write_text(json.dumps(value, indent=2) + '\n')
    temp.replace(E / name)


def read(*args):
    return json.loads(subprocess.check_output(K + list(args) + ['-o', 'json'], env=env, timeout=15))


def identity():
    ns = read('get', 'ns', 'ops-system')
    node = read('get', 'node', owner['name'] + '-control-plane')
    key = read('-n', 'ops-system', 'get', 'secret', 'ops-openbao-auto-unseal')
    license = read('-n', 'ops-system', 'get', 'configmap', 'ops-platform-license')
    claims = read('-n', 'ops-system', 'get', 'pvc')['items']
    return dict(namespaceUID=ns['metadata']['uid'], nodeUID=node['metadata']['uid'],
                nodeSystemUUID=node['status']['nodeInfo']['systemUUID'], keyUID=key['metadata']['uid'],
                keyDataDigest=hashlib.sha256(json.dumps(key['data'], sort_keys=True).encode()).hexdigest(),
                licenseUID=license['metadata']['uid'], licenseDigest=hashlib.sha256(license['data']['license'].encode()).hexdigest(),
                claims=sorted((c['metadata']['uid'], c['spec']['volumeName']) for c in claims))


baseline_identity = identity()
stop = threading.Event()
diagnostics = []
diagnostic_errors = []
baseline_pods = None
certificates = {}
bao_host = 'ops-openbao.ops-system.svc.cluster.local'
bao_context = ssl.create_default_context(cafile=str(P / 'openbao-ca.pem'))
bao_token = json.loads((P / 'openbao-recovery.json').read_text())['rootToken']


def bao_get(path):
    connection = http.client.HTTPSConnection(bao_host, 8200, context=bao_context, timeout=8)
    try:
        connection.sock = bao_context.wrap_socket(socket.create_connection(('127.0.0.1', 28201), 5), server_hostname=bao_host)
        connection.request('GET', path, headers={'X-Vault-Token': bao_token})
        reply = connection.getresponse()
        data = reply.read()
        assert reply.status == 200, 'read-only PKI metadata unavailable'
        return json.loads(data)['data']
    finally:
        connection.close()


def capture_certificates():
    for serial in bao_get('/v1/pki/certs?list=true')['keys']:
        if serial in certificates:
            continue
        cert = x509.load_pem_x509_certificate(bao_get('/v1/pki/cert/' + serial)['certificate'].encode())
        try:
            is_ca = cert.extensions.get_extension_for_class(x509.BasicConstraints).value.ca
        except x509.ExtensionNotFound:
            is_ca = False  # RFC 5280 permits this extension to be absent on an end entity.
        if is_ca:
            continue
        try:
            san = cert.extensions.get_extension_for_class(x509.SubjectAlternativeName).value
        except x509.ExtensionNotFound:
            continue  # Not an exact-SAN platform workload certificate.
        certificates[serial] = dict(serial=serial, subject=cert.subject.rfc4514_string(),
                                    dns=san.get_values_for_type(x509.DNSName),
                                    uri=san.get_values_for_type(x509.UniformResourceIdentifier),
                                    notBefore=cert.not_valid_before_utc.isoformat(), notAfter=cert.not_valid_after_utc.isoformat(),
                                    firstObservedAt=now())
    write('lifetime-public-certificates.json', list(certificates.values()))


def checkpoint():
    global baseline_pods, last_metric
    objects = read('-n', 'ops-system', 'get', 'pods,services,pvc')['items']
    counts = {kind: sum(item['kind'] == kind for item in objects) for kind in ['Pod', 'Service', 'PersistentVolumeClaim']}
    assert counts == {'Pod': 12, 'Service': 11, 'PersistentVolumeClaim': 6}
    pods = [v for v in objects if v['kind'] == 'Pod']
    assert all(p['status']['phase'] == 'Running' and all(c['ready'] for c in p['status']['containerStatuses']) for p in pods)
    identities = {p['metadata']['uid']: {c['name']: c['restartCount'] for c in p['status']['containerStatuses']} for p in pods}
    if baseline_pods is None:
        baseline_pods = identities
    assert identities == baseline_pods, 'unexpected Pod replacement or restart'
    worker = sorted((p for p in pods if p['metadata']['labels'].get('ops.platform.io/component') == 'worker'), key=lambda p: p['metadata']['name'])[0]
    uid = worker['metadata']['uid']
    selector = f'container_cpu_usage_seconds_total{{tenant="{tenant}",cluster="{owner["clusterUID"]}",namespace="ops-system",uid="{uid}",collector="victoriametrics-kubernetes/v1"}}'
    metrics = sources.metrics('timestamp(' + selector + ')')
    assert metrics, 'actual Worker metric missing'
    metric_at = max(float(row['value'][1]) for row in metrics)
    assert abs(time.time() - metric_at) < 60, 'actual metric stale'
    if last_metric is not None:
        assert metric_at >= last_metric, 'stored metric timestamp moved backwards'
    last_metric = metric_at
    logs = sources.logs(f'tenant:{json.dumps(tenant)} cluster:{json.dumps(owner["clusterUID"])} collector:"vlagent-kubernetes/v1" kubernetes.pod_uid:{json.dumps(uid)} | sort by (_time) desc | limit 1')
    assert logs, 'actual Worker log missing'
    log = logs[0]
    assert abs(time.time() - dt.datetime.fromisoformat(log['_time'].replace('Z', '+00:00')).timestamp()) < 90, 'actual log stale'
    assert log['kubernetes.pod_uid'] == uid and log['kubernetes.namespace_uid'] == baseline_identity['namespaceUID']
    assert log.get('kubernetes.container_id'), 'actual log container identity missing'
    sql = f"SELECT json_build_object('latestCoverageAt',max(observed_at),'checkpoints',count(*),'collectorCount',count(DISTINCT collector_id),'sourceRevisions',json_agg(DISTINCT source_revision)) FROM platform.resource_observation_coverage WHERE tenant_id='{tenant}' AND checkpoint_kind!='legacy'"
    coverage = json.loads(subprocess.check_output(K + ['-n', 'ops-system', 'exec', 'ops-postgresql-0', '--', 'psql', '-U', 'ops_bootstrap', '-d', 'ops', '-At', '-c', sql], env=env, timeout=15))
    assert coverage['checkpoints'] and coverage['collectorCount']
    age = time.time() - dt.datetime.fromisoformat(coverage['latestCoverageAt']).timestamp()
    assert 0 <= age < 60, 'coverage heartbeat stale'
    assert identity() == baseline_identity, 'license, key, node or storage identity changed'
    capture_certificates()
    diagnostics.append(dict(at=now(), counts=counts, identitiesUnchanged=True, coverage=coverage,
                            workerUID=uid, latestMetricTimestamp=metric_at, latestLogTimestamp=log['_time'],
                            latestLogSHA256='sha256:' + hashlib.sha256(log['_msg'].encode()).hexdigest(),
                            logNamespaceUID=log['kubernetes.namespace_uid'], logContainerID=log['kubernetes.container_id']))
    write('lifetime-checkpoints.json', diagnostics)


def diagnostics_loop():
    while not stop.wait(45):
        try:
            checkpoint()
        except Exception as error:
            diagnostic_errors.append(dict(at=now(), errorType=type(error).__name__, message=str(error)))
            write('lifetime-diagnostic-errors.json', diagnostic_errors)


forward = subprocess.Popen(K + ['-n', 'ops-system', 'port-forward', 'svc/ops-openbao', '28201:8200'], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
report = dict(status='running', startedAt=now(), plannedSeconds=5400, cadenceSeconds=4,
              payloadDigest=json.loads((B / 'bundle/bundle.lock.json').read_text())['payload']['digest'],
              clusterUID=owner['clusterUID'], runtimeConfigurationMutation=False, loginCallsDuringObservation=0,
              scope='owned ARM64 runtime only; real TTL and pool rotation, source gaps remain partial')
samples = []
thread = None
source_context = None
try:
    for _ in range(100):
        try:
            socket.create_connection(('127.0.0.1', 28201), 1).close()
            break
        except OSError:
            time.sleep(.2)
    source_context = source_module.Sources()
    sources = source_context.__enter__()
    checkpoint()
    initial_api = [c for c in certificates.values() if any('/sa/ops-api' in u for u in c['uri']) or any(d.startswith('ops-api.') for d in c['dns'])]
    assert initial_api, 'actual API leaf metadata required'
    baseline_api = max(initial_api, key=lambda c: c['notAfter'])
    report['initialAPILeaf'] = baseline_api
    thread = threading.Thread(target=diagnostics_loop, daemon=True)
    thread.start()
    with module.API() as api, (E / 'lifetime-samples.jsonl').open('x') as output:
        assert api.session()['loginName'] == 'ops-admin'
        session_hash = hashlib.sha256(api.cookie.encode()).hexdigest()
        started = time.monotonic()
        deadline = started + 5400
        next_sample = started
        while True:
            sampled = time.monotonic()
            sample = dict(at=now(), elapsedSeconds=round(sampled - started, 4))
            for kind, path in [('capability', '/api/v1/capabilities?clusterUid=' + owner['clusterUID']),
                               ('resource', '/api/v1/resources?clusterUid=' + owner['clusterUID'] + '&limit=1')]:
                connection = http.client.HTTPConnection('127.0.0.1', 28082, timeout=2)
                try:
                    connection.request('GET', path, headers={'Origin': module.origin, 'Sec-Fetch-Site': 'same-origin', 'Cookie': '__Host-ops-session=' + api.cookie})
                    reply = connection.getresponse()
                    raw = reply.read()
                    sample[kind] = dict(status=reply.status, body=json.loads(raw))
                except (OSError, ValueError, http.client.HTTPException) as error:
                    sample[kind] = dict(transportError=type(error).__name__)
                finally:
                    connection.close()
            samples.append(sample)
            output.write(json.dumps(sample, separators=(',', ':')) + '\n')
            output.flush()
            report.update(observedSeconds=round(time.monotonic() - started, 3), samples=len(samples),
                          unexpectedAuthorizationResponses=sum(v.get('status') in (401, 403) for s in samples for v in [s['capability'], s['resource']]),
                          non200Responses=sum(v.get('status') != 200 for s in samples for v in [s['capability'], s['resource']]))
            write('certificate-lifetime-observation.json', report)
            if sampled >= deadline:
                break
            next_sample += 4
            time.sleep(max(0, next_sample - time.monotonic()))
        assert api.session()['loginName'] == 'ops-admin'
        assert hashlib.sha256(api.cookie.encode()).hexdigest() == session_hash
        assert api.call('GET', '/api/v1/license/status')['data']['status'] == 'ACTIVE'
    stop.set()
    thread.join(60)
    assert not thread.is_alive()
    checkpoint()
    assert diagnostics[-1]['latestMetricTimestamp'] > diagnostics[0]['latestMetricTimestamp'], 'stored metrics did not advance across the window'
    assert dt.datetime.fromisoformat(diagnostics[-1]['latestLogTimestamp'].replace('Z', '+00:00')) > dt.datetime.fromisoformat(diagnostics[0]['latestLogTimestamp'].replace('Z', '+00:00')), 'stored logs did not advance across the window'
    assert not diagnostic_errors, 'diagnostic failures retained; qualification blocked'
    report['maxSampleIntervalSeconds'] = max(b['elapsedSeconds'] - a['elapsedSeconds'] for a, b in zip(samples, samples[1:]))
    assert report['maxSampleIntervalSeconds'] <= 5, 'continuous-call cadence not established'
    assert report['unexpectedAuthorizationResponses'] == 0, 'unexpected authenticated 401/403 blocks release'
    assert dt.datetime.now(dt.timezone.utc) > dt.datetime.fromisoformat(baseline_api['notAfter'])
    replacements = [c for c in certificates.values() if c['serial'] != baseline_api['serial'] and c['uri'] == baseline_api['uri'] and c['dns'] == baseline_api['dns'] and c['notAfter'] > baseline_api['notAfter']]
    assert replacements, 'actual API replacement leaf was not observed'
    assert all(v.get('status') in (200, 503) for s in samples for v in [s['capability'], s['resource']]), 'unexplained response requires repair'
    report.update(status='runtime_passed_coverage_review_pending', endedAt=now(), sameSessionPreserved=True,
                  initialLeafExpiredDuringObservation=True, actualReplacementLeafObserved=True,
                  replacementAPILeaves=replacements, restartCountBaseline=baseline_pods,
                  manualUnsealCalls=0, historicalCompletenessPromoted=False)
    write('certificate-lifetime-observation.json', report)
    print('Real 90-minute authenticated lifetime test completed; persisted gap review remains required')
except BaseException as error:
    report.update(status='failed', endedAt=now(), failureType=type(error).__name__, failure=str(error))
    write('certificate-lifetime-observation.json', report)
    raise
finally:
    stop.set()
    if thread:
        thread.join(60)
    if source_context:
        source_context.__exit__(None, None, None)
    forward.terminate()
    forward.wait(timeout=10)
