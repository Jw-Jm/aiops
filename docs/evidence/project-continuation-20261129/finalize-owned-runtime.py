#!/usr/bin/env python3
"""Stop this run's rejected target while retaining protected evidence and the old current package."""
import datetime
import json
from pathlib import Path
import subprocess

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/project-continuation-20261129'
N = E / 'final-recovery'
def load(path):
    return json.loads(path.read_text())
def command(*args):
    return subprocess.check_output(args, timeout=45)
ready = load(E / 'final-release-readiness.json')
retirement = load(E / 'failed-candidate-retirement.json')
steady = load(N / 'steady-runtime-observation.json')
assert ready['status'] == 'held_lifetime_gate_failed_unreleased_source_fix'
assert retirement['status'] == 'failed_candidate_payload_retired' and retirement['installablePayloadCount'] == 1
assert steady['status'] == 'failed'
assert retirement['retiredPayloadDigest'] == ready['payloadDigest'] == steady['payloadDigest']
assert load(E / 'bounded-runtime-qualification-refusal.json')['status'] == 'refused_as_expected'
assert load(N / 'capability-transition-observation.json')['status'] == 'completed_diagnostics_strict_gate_still_failed'
canonical = load(ROOT / 'artifacts/current-release/arm64/bundle.lock.json')['payload']['digest']
assert canonical == retirement['canonicalPayloadDigest'] == ready['canonicalPayloadDigest']
archive = load(N / 'owned-archive-after.json')
assert archive['status'] == 'passed' and archive['preRestartExactVersionCiphertextAndRetentionUnchanged']
assert archive['objectVersions'] and archive['complianceRetention'] and archive['bucketVersioning']
assert load(N / 'protected-evidence-after.json')['samePriorFacts']
assert command('kubectl', 'config', 'current-context').decode().strip() == 'orbstack'
previous = load(E / 'main-runtime-before-artifact-promotion.json')
namespace = json.loads(command('kubectl', '--context', 'orbstack', 'get', 'namespace', 'ops-system', '-o', 'json'))
pods = json.loads(command('kubectl', '--context', 'orbstack', '-n', 'ops-system', 'get', 'pods', '-o', 'json'))['items']
assert namespace['metadata']['uid'] == previous['namespaceUID']
old_images = {image for pod in previous['pods'] for image in pod['images']}
new_images = {container['image'] for pod in pods for container in pod['spec']['containers']}
assert new_images == old_images
(E / 'main-runtime-after-candidate-retirement.json').write_text(json.dumps(dict(
    status='passed', at=datetime.datetime.now(datetime.timezone.utc).isoformat(), context='orbstack',
    namespaceUID=namespace['metadata']['uid'], podCount=len(pods), images=sorted(new_images),
    namespaceAndImagesUnchanged=True, readOnly=True, runtimeReplacedByThisGoal=False,
    currentPackagePayloadDigest=canonical, rejectedCandidatePayloadDigest=ready['payloadDigest'], candidatePromoted=False,
    runningEnvironmentBaselinePayloadDigest=previous['oldCanonicalPayloadDigest']), indent=2) + '\n')
processes = command('ps', '-axo', 'pid,command').decode().splitlines()
assert not any('port-forward' in line and ('kind-ops-acceptance-20261129 ' in line or 'kind-ops-acceptance-20261130 ' in line) for line in processes)
retained = []
for name, cid in [('acceptance-20261129-5h', 'd1b5268935b67857f7e337ca8332f41640a169a803c6c013c743b0d3886c086d'),
                  ('acceptance-20261130-5h', '340fa3af16e9a6a136b1672109f78ac93582e2fcafb73ca0806fa621f1ca9523')]:
    private = Path.home() / '.local/share/ops-platform' / name
    owner = load(private / 'owner.json')
    assert owner['nodeContainerID'] == cid
    container = json.loads(command('docker', 'inspect', cid))[0]
    assert container['Config']['Labels']['io.x-k8s.kind.cluster'] == owner['name']
    assert owner['name'] in ('ops-acceptance-20261129', 'ops-acceptance-20261130')
    if name == 'acceptance-20261129-5h':
        assert not container['State']['Running'], 'prior retired fixture was unexpectedly restarted'
        versions = load(E / 'failed-candidate-fixture-retirement.json')['protectedObjectVersions']
    else:
        assert owner['clusterUID'] == ready['clusterUID'] and container['State']['Running']
        subprocess.run(['docker', 'stop', '--time', '30', cid], capture_output=True, check=True, timeout=45)
        versions = len(archive['objectVersions'])
    assert not json.loads(command('docker', 'inspect', cid))[0]['State']['Running']
    assert (private / 'kubeconfig').is_file() and (private / 'openbao-static-backup.json').is_file()
    retained.append(dict(clusterUID=owner['clusterUID'], nodeContainerID=cid, running=False,
                         protectedObjectVersionsObservedBeforeStop=versions, privateIdentityRetained=True,
                         storageRemoved=False, reason='protected COMPLIANCE archive hold; no active acceptance services'))
(E / 'acceptance-runtime-retirement.json').write_text(json.dumps(dict(
    status='stopped_protected_data_retained', at=datetime.datetime.now(datetime.timezone.utc).isoformat(),
    retainedTargets=retained, mainNamespaceAndImagesUnchanged=True, defaultContext='orbstack',
    ownedPortForwardsAbsent=True, acceptanceClustersDeleted=False,
    scope='only two explicitly owned targets stopped; protected storage/identity retained; not a claim of zero machine-wide residuals'), indent=2) + '\n')
print('Owned acceptance targets stopped; protected storage retained; main environment unchanged')
