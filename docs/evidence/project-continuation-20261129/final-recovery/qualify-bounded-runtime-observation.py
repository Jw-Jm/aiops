#!/usr/bin/env python3
"""Qualify bounded installation recovery while retaining failed zero-degradation/history gates."""
import datetime
import json
import os
from pathlib import Path
import subprocess

E = Path(__file__).resolve().parent
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
def load(name):
    return json.loads((E / name).read_text())
def at(value):
    return datetime.datetime.fromisoformat(value.replace('Z', '+00:00'))
def ready(row):
    cap = row.get('capability', {})
    data = cap.get('data') or {}
    return cap.get('status') == 200 and data.get('apiReady') is True and data.get('graphReady') is True and data.get('sourceDegraded') is False
assert ready(dict(capability=dict(status=200, data=dict(apiReady=True, graphReady=True, sourceDegraded=False))))
assert not ready(dict(capability=dict(status=200, data=dict(apiReady=True, graphReady=False, sourceDegraded=True))))
strict = load('steady-runtime-observation.json')
assert strict['status'] == 'failed' and strict['failure']['strictGatePassed'] is False
renewal = load('watch-renewal-http-observation.json')
assert renewal['status'] == 'completed' and renewal['mutations'] == 0
samples = renewal['samples']
assert len(samples) >= 20
assert all(row['capability'].get('status') == 200 and (row['capability'].get('data') or {}).get('apiReady') is True for row in samples)
assert all(row['resource'].get('status') in [200, 503] for row in samples)
not_ready = [row for row in samples if not ready(row)]
assert not_ready, 'must capture a real next natural capability transition, not infer the lost response'
assert any(row['resource'].get('status') == 503 or
           (row['resource'].get('meta') or {}).get('degradedSources') for row in samples), 'capture actual resource unavailability/degradation too'
last_bad = at(not_ready[-1]['at'])
recovered = next(row for row in samples if at(row['at']) > last_bad and ready(row) and row['resource'].get('status') == 200)
assert 0 <= (at(recovered['at']) - at(not_ready[0]['at'])).total_seconds() <= 300
assert ready(samples[-1]) and samples[-1]['resource'].get('status') == 200
coverage = load('observed-coverage-window-summary.json')
assert coverage['elapsedSeconds'] >= 5400 and coverage['historicalCompletenessPromoted'] is False
assert coverage['sourceHasRecordedGaps'] and len(coverage['streams']) == 34
assert len({row['gvr'] for row in coverage['streams']}) == 17
assert all(sum(row['gvr'] == gvr for row in coverage['streams']) == 2 for gvr in {row['gvr'] for row in coverage['streams']})
assert len({(row['sourceId'], row['sourceRevision'], row['sourceScopeDigest']) for row in coverage['streams']}) == 1
all_gaps = []
for stream in coverage['streams']:
    assert stream['sourceRevision'] == 1
    assert 0 <= stream['initialMarginSeconds'] <= 45 and 0 <= stream['finalMarginSeconds'] <= 45
    assert 0 <= stream['maxRecordedCheckpointGapSeconds'] <= 45
    for gap in stream['recordedGaps']:
        assert gap['recoveredAt'] and 0 <= gap['observedRecoverySeconds'] <= 300
        all_gaps.append(gap)
assert all_gaps
owner = json.loads((P / 'owner.json').read_text())
ENV = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
K = ['kubectl', '--context', 'kind-' + owner['name'], '-n', 'ops-system']
values = json.loads(subprocess.check_output(K + ['get', 'pods,services,pvc', '-o', 'json'], env=ENV))['items']
counts = {kind: sum(row['kind'] == kind for row in values) for kind in ['Pod','Service','PersistentVolumeClaim']}
assert counts == dict(Pod=12, Service=11, PersistentVolumeClaim=6)
pods = [row for row in values if row['kind'] == 'Pod']
assert all(row['status']['phase'] == 'Running' and all(c['ready'] for c in row['status']['containerStatuses']) for row in pods)
current_counts = {row['metadata']['uid']: {c['name']: c['restartCount'] for c in row['status']['containerStatuses']} for row in pods}
assert current_counts == load('owned-restart-acceptance.json')['cases'][-1]['restartCounts']
source = load('native-source-qualification.json')
assert source['status'] == 'passed' and source['sampleTimestampsAdvanced'] and source['originalLogMessageMatched']
assert max(row['latestStoredTimestamp'] for row in source['metrics']) >= at(coverage['windowEnd']).timestamp()-60
assert at(source['logOriginalTime']) >= at(coverage['windowEnd'])-datetime.timedelta(seconds=90)
diagnostic = load('capability-transition-observation.json')
assert diagnostic['status'] == 'completed_diagnostics_strict_gate_still_failed'
record = dict(status='passed_bounded_recovery_with_recorded_source_gaps', payloadDigest=strict['payloadDigest'],
    clusterUID=owner['clusterUID'], observationHorizonSeconds=coverage['elapsedSeconds'],
    firstPhaseLastSampleAt=strict['samples'][-1]['at'], detailedPhaseFirstSampleAt=diagnostic['samples'][0]['at'],
    samplingIntervalBetweenThosePhasesSeconds=(at(diagnostic['samples'][0]['at'])-at(strict['samples'][-1]['at'])).total_seconds(),
    zeroDegradationStrictGatePassed=False, firstFailingResponseCause='not_reconstructed',
    naturalRenewalNonReadySamples=len(not_ready), naturalRenewalFirstNonReadyAt=not_ready[0]['at'],
    naturalRenewalHealthyAgainAt=recovered['at'], naturalRenewalRecoveryObservedSeconds=(at(recovered['at'])-at(not_ready[0]['at'])).total_seconds(),
    recordedSourceGapIntervals=len(all_gaps), sourceGapsRetained=True, historicalCompletenessPromoted=False,
    podUIDsAndRestartCountsUnchanged=True, inventory=counts, productionQualified=False, longTermAvailabilityQualified=False,
    criteria='docs/evidence/project-continuation-20261129/runtime-observation-criteria.md',
    scope='bounded ARM64 installation/recovery only; sampled read gaps and actual watch renewal gaps retained; not ninety minutes zero degradation, continuous HTTP availability, complete history or whole product acceptance')
(E / 'bounded-runtime-observation.json').write_text(json.dumps(record, indent=2) + '\n')
print('Bounded recovery qualified with explicit source gaps; strict zero-degradation gate remains failed')
