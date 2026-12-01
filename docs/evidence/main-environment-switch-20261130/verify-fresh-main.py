#!/usr/bin/env python3
"""Verify actual main identities and an owned repeat-initialization refusal."""
import datetime
import json
import os
from pathlib import Path
import subprocess
import uuid

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/main-environment-switch-20261130'
P = Path.home() / '.local/share/ops-platform/current-release-20261130'
ENV = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
K = ['kubectl', '--context', 'orbstack']

def read(*args):
    return json.loads(subprocess.check_output(K + list(args) + ['-o', 'json'], env=ENV))

old = json.loads((E / 'main-before.json').read_text())
boot = json.loads((E / 'install-bootstrap.json').read_text())
assert json.loads((E / 'reset-execute.json').read_text())['after']['state'] == 'CLEAN'
assert json.loads((E / 'old-physical-data-removal.json').read_text())['allSixPreviousBackingPathsAbsent']
assert not (P.parent / 'current-release-20261124').exists()
assert not json.loads((E / 'openbao-before-initialization.json').read_text())['initialized']
assert json.loads((E / 'archive-before-initialization.json').read_text())['bucketCountBeforeInitialization'] == 0
assert json.loads((E / 'database-before-tenant.json').read_text()) == dict(tenants=0, audits=0, findings=0, incidents=0, version=80)
namespace = read('get', 'namespace', 'ops-system')
assert namespace['metadata']['uid'] == boot['namespaceUid'] != old['namespaceUID']
assert namespace['metadata']['labels']['ops.platform.io/installation-id'] == boot['installationId'] != old['installationID']
assert read('get', 'namespace', 'kube-system')['metadata']['uid'] == old['clusterUID']
pods = read('-n', 'ops-system', 'get', 'pods')['items']
services = read('-n', 'ops-system', 'get', 'services')['items']
claims = read('-n', 'ops-system', 'get', 'pvc')['items']
assert (len(pods), len(services), len(claims)) == (12, 11, 6)
assert all(p['status']['phase'] == 'Running' and all(c['ready'] for c in p['status']['containerStatuses']) for p in pods)
assert not any(any(s in item['metadata']['name'] for s in ['canary', 'investigator', 'keycloak', 'deepflow', 'offline-policy', 'oldpaths']) for item in pods + services)
old_claims = {v['claimUID'] for v in old['volumes']}
old_volumes = {v['volumeUID'] for v in old['volumes']}
volumes = []
for claim in claims:
    pv = read('get', 'pv', claim['spec']['volumeName'])
    assert claim['metadata']['uid'] not in old_claims and pv['metadata']['uid'] not in old_volumes
    assert pv['spec']['persistentVolumeReclaimPolicy'] == 'Delete'
    volumes.append(dict(claimUID=claim['metadata']['uid'], volumeUID=pv['metadata']['uid']))
first = json.loads((E / 'first-tenant-native.json').read_text())
prior = json.loads((ROOT / 'artifacts/current-release/license-acceptance/evidence/first-tenant-native.json').read_text())
prior_binding = json.loads((ROOT / 'artifacts/current-release/license-acceptance/evidence/fresh-install-acceptance.json').read_text())
assert prior_binding['namespaceUID'] == old['namespaceUID'] and prior_binding['installationID'] == old['installationID']
tenant, prior_tenant, prior_user = [str(uuid.UUID(s)) for s in [first['tenantId'], prior['tenantId'], prior['userId']]]
assert tenant != prior_tenant and first['userId'] != prior_user
sql = f"SELECT json_build_object('tenants',(SELECT count(*) FROM platform.tenants),'oldTenant',(SELECT count(*) FROM platform.tenants WHERE tenant_id='{prior_tenant}'),'oldAdmin',(SELECT count(*) FROM identity.accounts WHERE user_id='{prior_user}'),'newTenant',(SELECT count(*) FROM platform.tenants WHERE tenant_id='{tenant}'),'accounts',(SELECT count(*) FROM identity.accounts),'migrationVersion',(SELECT max(version_id) FROM public.goose_db_version WHERE is_applied))"
db = json.loads(subprocess.check_output(K + ['-n', 'ops-system', 'exec', 'ops-postgresql-0', '--', 'psql', '-U', 'ops_bootstrap', '-d', 'ops', '-At', '-c', sql], env=ENV))
assert db == dict(tenants=1, oldTenant=0, oldAdmin=0, newTenant=1, accounts=1, migrationVersion=80)
retry = subprocess.run([str(ROOT / 'artifacts/current-release/tools/opsctl'), 'bootstrap', 'environment', '--config', str(P / 'environment.json'), '--secrets-file', str(P / 'dependency-secrets.json'), '--bundle', str(ROOT / 'artifacts/current-release/arm64'), '--key', str(P.parent / 'task-2.7-core/bundle-trust-public.pem'), '--license-file', str(P / 'cluster.lic')], env=ENV, cwd=P / 'installer-source', capture_output=True, text=True, timeout=45)
assert retry.returncode != 0 and 'ENVIRONMENT_RESIDUAL' in retry.stderr and json.loads(retry.stdout)['state'] == 'RESIDUAL'
assert read('get', 'namespace', 'ops-system')['metadata']['uid'] == boot['namespaceUid']
report = dict(status='passed', capturedAt=datetime.datetime.now(datetime.timezone.utc).isoformat(), clusterUID=old['clusterUID'], namespaceUID=boot['namespaceUid'], installationID=boot['installationId'], sameClusterNewInstallation=True, sixNewVolumes=volumes, oldPrivateRootAbsent=True, oldPhysicalPathsAbsent=True, beforeTenant=dict(tenants=0,audits=0,findings=0,incidents=0,version=80), afterInitialization=db, archiveInitiallyEmpty=True, openbaoInitiallyUninitialized=True, counts=dict(pods=12,services=11,PVCs=6), allContainersReady=True, noTemporaryOrDisabledService=True, repeatInitializationRefused=True, model='pending', priorTenantIdentitySource='artifacts/current-release/license-acceptance/evidence/first-tenant-native.json')
(E / 'fresh-main-acceptance.json').write_text(json.dumps(report, indent=2) + '\n')
print('Fresh main identities, empty initialization, 12/11/6 inventory and residual refusal verified')
