#!/usr/bin/env python3
"""Require actual bounded ARM64 evidence before promoting the single local package."""
import base64
import hashlib
import json
import os
from pathlib import Path
import subprocess

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/project-continuation-20261129'
N = E / 'final-recovery'
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
def load(path):
    return json.loads(path.read_text())
owner = load(P / 'owner.json')
manifest = load(BASE / 'bundle/bundle.lock.json')
digest = manifest['payload']['digest']
proofs = {}
for name in ['candidate-native-bundle-verification.json', 'source-binding-verification.json', 'management-tool-verification.json']:
    result = load(E / name)
    assert result['payloadDigest'] == digest
    assert result.get('status') == 'passed' or result.get('signatureVerified')
    proofs[name] = True
assert load(E / 'source-binding-verification.json')['runtimeSourceFilesMatchCurrentRoot']
for stage in ['bootstrap', 'dependencies', 'bootstrap-api', 'business']:
    receipt = load(N / ('install-' + stage + '-receipt.json'))
    assert receipt['exitCode'] == 0 and receipt['clusterUID'] == owner['clusterUID'] and receipt['payloadDigest'] == digest
    proofs['detached-formal-stage-' + stage] = True
assert load(N / 'environment-before-bootstrap.json')['state'] == 'CLEAN'
assert load(N / 'database-before-tenant.json') == dict(tenants=0, audits=0, findings=0, incidents=0, version=80)
assert load(N / 'archive-before-initialization.json')['bucketCountBeforeInitialization'] == 0
assert load(N / 'cold-import-and-prerequisites.json')['distinctTargetImageDigestsAbsentBeforeImport'] == 12
proofs['empty-database-and-archive-and-target-image-records'] = True
assert load(N / 'native-source-qualification.json')['status'] == 'passed'
assert load(N / 'scoped-native-authority.json')['status'] == 'passed'
assert load(N / 'scoped-user-disabled.json')['data']['status'] == 'disabled'
revoked = load(N / 'scoped-user-revoked.json')['data']
assert revoked['status'] == 'active' and revoked['roleGrants'] == []
assert load(N / 'negative-preflight-acceptance.json')['status'] == 'passed'
cross_cluster = load(N / 'cross-cluster-license-rejection.json')
assert cross_cluster['actualOtherClusterUID'] != cross_cluster['licensedClusterUID']
assert 'LICENSE_CLUSTER_MISMATCH' in cross_cluster['diagnostic']
assert load(N / 'browser-acceptance.json')['status'] == 'passed'
proofs['real-native-sources-permissions-historical-uid-negatives-browser'] = True
restarts = load(N / 'owned-restart-acceptance.json')
assert restarts['status'] == 'passed' and restarts['payloadDigest'] == digest
assert [case['case'] for case in restarts['cases']] == ['OpenBao Pod replacement', 'API Worker Web rollout', 'owned cluster container restart']
assert all(case['status'] == 'passed' and case['manualUnsealCalls'] == 0 and case['observedStableSeconds'] >= 300 for case in restarts['cases'])
assert restarts['cases'][0]['otherPodUIDsAndRestartCountsUnchanged']
assert load(N / 'stable-machine-id-prerequisite.json')['databaseOrPlatformIdentityRulesModified'] is False
assert restarts['finalIdentity']['nodeSystemUUID'] == load(N / 'stable-machine-id-prerequisite.json')['expectedSystemUUID']
assert restarts['finalIdentity']['keyID'] == load(N / 'static-seal-initialization.json')['keyId']
assert load(N / 'restart-egress-restoration.json')['directPublic443RejectedAfterRestoration']
proofs['automatic-unseal-and-three-bounded-restart-cases'] = True
for name in ['protected-evidence-before.json', 'protected-evidence-after.json']:
    result = load(N / name)
    assert result['status'] == 'passed' and len(result['facts']) == 3
assert load(N / 'protected-evidence-after.json')['samePriorFacts']
assert load(N / 'owned-archive-after.json')['preRestartExactVersionCiphertextAndRetentionUnchanged']
proofs['exact-archive-versions-key-and-compliance-retention'] = True
steady = load(N / 'steady-runtime-observation.json')
assert steady['status'] == 'passed' and steady['payloadDigest'] == digest
assert steady['observedSeconds'] >= 5400 and len(steady['samples']) >= 90
proofs['ninety-minute-sampled-runtime-and-collection-observation'] = True
assert load(E / 'public-private-boundary.json')['status'] == 'passed'
source_map = load(E / 'release-material-source-map.json')
assert source_map['payloadDigest'] == digest and source_map['unreferencedFiles'] == 0
proofs['source-notice-sbom-and-private-input-boundary'] = True
prior = load(E / 'candidate-attempt-04-archive-preparation/bundle.lock.json')
old_materials = {m['name']: m for m in prior['materials']}
current = {m['name']: m for m in manifest['materials']}
for name in ['opsctl', 'ops-dependencies-chart', 'ops-platform-chart', 'ops-collection-chart']:
    assert current[name]['digest'] == old_materials[name]['digest']
assert load(E / 'residual-reinstall-cleanup.json')['status'] == 'passed'
proofs['six-volume-residual-reset-reused-by-identical-cli-and-charts'] = True
ENV = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
items = json.loads(subprocess.check_output(['kubectl', '--context', 'kind-' + owner['name'], '-n', 'ops-system', 'get', 'pods,services,pvc', '-o', 'json'], env=ENV))['items']
counts = {kind: sum(item['kind'] == kind for item in items) for kind in ['Pod', 'Service', 'PersistentVolumeClaim']}
assert counts == {'Pod': 12, 'Service': 11, 'PersistentVolumeClaim': 6}
def current_object(*args):
    return json.loads(subprocess.check_output(['kubectl', '--context', 'kind-' + owner['name'], *args, '-o', 'json'], env=ENV))
current_namespace = current_object('get', 'namespace', 'ops-system')
current_key = current_object('-n', 'ops-system', 'get', 'secret', 'ops-openbao-auto-unseal')
current_license = current_object('-n', 'ops-system', 'get', 'configmap', 'ops-platform-license')
current_node = current_object('get', 'node', owner['name'] + '-control-plane')
persistent = restarts['finalIdentity']
assert current_namespace['metadata']['uid'] == persistent['namespaceUID']
assert current_key['metadata']['uid'] == persistent['keySecretUID']
assert base64.b64decode(current_key['data']['keyId']).decode() == persistent['keyID']
assert current_license['metadata']['uid'] == persistent['licenseUID']
assert hashlib.sha256(current_license['data']['license'].encode()).hexdigest() == persistent['licenseSHA256']
assert current_node['metadata']['uid'] == persistent['nodeUID']
assert current_node['status']['nodeInfo']['systemUUID'] == persistent['nodeSystemUUID']
assert sorted(item['metadata']['uid'] for item in items if item['kind'] == 'PersistentVolumeClaim') == persistent['claimUIDs']
proofs['fresh-final-persistent-identity-comparison'] = True
expected = {m['imageReferenceDigest'] for m in source_map['materials'] if m['kind'] == 'container-image' and m['name'] != 'holmesgpt'}
actual = set()
for pod in (item for item in items if item['kind'] == 'Pod'):
    assert pod['status']['phase'] == 'Running' and all(c['ready'] for c in pod['status']['containerStatuses'])
    for container in pod['spec'].get('initContainers', []) + pod['spec']['containers']:
        assert container['imagePullPolicy'] == 'Never' and '@sha256:' in container['image']
        actual.add(container['image'].split('@')[-1])
assert actual == expected, (actual - expected, expected - actual)
proofs['expected-steady-inventory-and-exact-signed-images-never-pull'] = True
record = dict(status='passed_bounded_arm64_development_delivery', payloadDigest=digest, clusterUID=owner['clusterUID'],
              proofs=proofs, inventory=counts, model='pending', mainRuntimeReplaced=False, productionQualified=False,
              physicalHostRebootForThisCandidate='not_reexecuted',
              deferred=['AMD64 native delivery', 'KubeVirt/CDI', 'Trace completion', 'PyRCA enablement', 'production HA/DR'],
              scope='one-node ARM64 clean offline installation and material-bound reset reuse, current business/source/permission/archive and restart gates; not all product modules, visuals, real model quality or original40-case reacceptance')
(E / 'final-release-readiness.json').write_text(json.dumps(record, indent=2) + '\n')
print('Bounded ARM64 release evidence ready; whole product and original40-case acceptance are not promoted')
