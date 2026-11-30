#!/usr/bin/env python3
"""Observe real owned runtime stability, fresh collection and coverage heartbeats."""
import datetime
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import time

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/project-continuation-20261129/final-recovery'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
owner = json.loads((P / 'owner.json').read_text())
ENV = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
K = ['kubectl', '--context', 'kind-' + owner['name'], '-n', 'ops-system']
assert json.loads((E / 'owned-restart-acceptance.json').read_text())['status'] == 'passed'
assert json.loads((E / 'protected-evidence-after.json').read_text())['status'] == 'passed'
def module(name, file):
    spec = importlib.util.spec_from_file_location(name, E / file)
    value = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(value)
    return value
api_module = module('steady_api', 'api-read.py')
sources_module = module('steady_sources', 'native-sources.py')
tenant = json.loads((BASE / 'business-values.json').read_text())['humanAuth']['tenantId']
report = dict(status='running', clusterUID=owner['clusterUID'], payloadDigest=json.loads((BASE / 'bundle/bundle.lock.json').read_text())['payload']['digest'],
              plannedObservationSeconds=5400, samples=[], scope='single owned ARM64 node, current namespace, read-only business/collection and actual coverage checkpoints; not HA, all fault cases or completeness of prior windows')
start = time.monotonic()
baseline = None
last_metric = None
with sources_module.Sources() as sources:
    while True:
        values = json.loads(subprocess.check_output(K + ['get', 'pods,services,pvc', '-o', 'json'], env=ENV))['items']
        counts = {kind: sum(item['kind'] == kind for item in values) for kind in ['Pod', 'Service', 'PersistentVolumeClaim']}
        assert counts == {'Pod': 12, 'Service': 11, 'PersistentVolumeClaim': 6}
        pods = [item for item in values if item['kind'] == 'Pod']
        assert all(pod['status']['phase'] == 'Running' and all(c['ready'] for c in pod['status']['containerStatuses']) for pod in pods)
        identities = {pod['metadata']['uid']: {c['name']: c['restartCount'] for c in pod['status']['containerStatuses']} for pod in pods}
        if baseline is None:
            baseline = identities
        assert identities == baseline, 'Pod identity or restart count changed during observation'
        worker = next(pod for pod in pods if pod['metadata']['labels'].get('ops.platform.io/component') == 'worker')
        uid = worker['metadata']['uid']
        selector = f'container_cpu_usage_seconds_total{{tenant="{tenant}",cluster="{owner["clusterUID"]}",namespace="ops-system",uid="{uid}",collector="victoriametrics-kubernetes/v1"}}'
        rows = sources.metrics('timestamp(' + selector + ')')
        assert rows
        latest_metric = max(float(row['value'][1]) for row in rows)
        assert abs(time.time() - latest_metric) < 60
        if last_metric is not None:
            assert latest_metric > last_metric
        last_metric = latest_metric
        logs = sources.logs(f'tenant:{json.dumps(tenant)} cluster:{json.dumps(owner["clusterUID"])} collector:"vlagent-kubernetes/v1" kubernetes.pod_uid:{json.dumps(uid)} | sort by (_time) desc | limit 1')
        assert logs
        latest_log = datetime.datetime.fromisoformat(logs[0]['_time'].replace('Z', '+00:00'))
        assert abs(datetime.datetime.now(datetime.timezone.utc).timestamp() - latest_log.timestamp()) < 90
        with api_module.API() as api:
            assert api.session()['loginName'] == 'ops-admin'
            assert api.call('GET', '/api/v1/license/status')['data']['status'] == 'ACTIVE'
            capability = api.call('GET', '/api/v1/capabilities?clusterUid=' + owner['clusterUID'])['data']
            assert capability['apiReady'] and capability['graphReady'] and not capability['sourceDegraded']
            assert api.call('GET', '/api/v1/admin/model-connections')['data'] == []
        sql = f"SELECT json_build_object('latestCoverageAt',max(observed_at),'checkpoints',count(*),'collectorCount',count(DISTINCT collector_id),'sourceRevisions',json_agg(DISTINCT source_revision)) FROM platform.resource_observation_coverage WHERE tenant_id='{tenant}' AND checkpoint_kind!='legacy'"
        coverage = json.loads(subprocess.check_output(K + ['exec', 'ops-postgresql-0', '--', 'psql', '-U', 'ops_bootstrap', '-d', 'ops', '-At', '-c', sql], env=ENV))
        assert coverage['checkpoints'] and coverage['collectorCount']
        at = datetime.datetime.fromisoformat(coverage['latestCoverageAt'].replace('Z', '+00:00'))
        assert abs(datetime.datetime.now(datetime.timezone.utc).timestamp() - at.timestamp()) < 60
        report['samples'].append(dict(at=datetime.datetime.now(datetime.timezone.utc).isoformat(), elapsedSeconds=round(time.monotonic()-start, 3),
            counts=counts, podUIDsAndRestartCountsUnchanged=True, latestMetricTimestamp=latest_metric, latestLogTimestamp=latest_log.isoformat(),
            license='ACTIVE', graphReady=True, sourceDegraded=False, model='pending', coverage=coverage))
        report['observedSeconds'] = round(time.monotonic() - start, 3)
        if time.monotonic() - start >= report['plannedObservationSeconds']:
            report.update(status='passed', restartCountBaseline=baseline, noRuntimeMutations=True)
        (E / 'steady-runtime-observation.json').write_text(json.dumps(report, indent=2) + '\n')
        if report['status'] == 'passed':
            break
        time.sleep(min(60, max(0, report['plannedObservationSeconds'] - (time.monotonic() - start))))
print('Owned runtime stability, advancing metrics/logs and coverage checkpoints observed for ninety minutes')
