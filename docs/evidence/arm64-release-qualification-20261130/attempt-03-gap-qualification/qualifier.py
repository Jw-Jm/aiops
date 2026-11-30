#!/usr/bin/env python3
"""Qualify bounded current recovery without upgrading incomplete source history."""
import datetime as dt
import json
from pathlib import Path
from lifetime_response_rules import degraded, self_check

self_check()

E = Path(__file__).resolve().parent
read = lambda name: json.loads((E / name).read_text())
report = read('certificate-lifetime-observation.json')
assert report['status'] == 'runtime_passed_coverage_review_pending'
assert report['observedSeconds'] >= 5400 and report['maxSampleIntervalSeconds'] <= 5
assert report['unexpectedAuthorizationResponses'] == 0
assert report['sameSessionPreserved'] and report['actualReplacementLeafObserved'] and report['initialLeafExpiredDuringObservation']
samples = [json.loads(line) for line in (E / 'lifetime-samples.jsonl').read_text().splitlines()]
assert len(samples) == report['samples']
coverage = read('observed-coverage-window-summary.json')
assert coverage['clusterUID'] == report['clusterUID']
stamp = lambda value: dt.datetime.fromisoformat(value.replace('Z', '+00:00')).timestamp()
gaps = []
for stream in coverage['streams']:
    assert stream['initialMarginSeconds'] <= 60 and stream['finalMarginSeconds'] <= 60
    assert stream['maxRecordedCheckpointGapSeconds'] <= 60, 'unexplained checkpoint silence'
    for gap in stream['recordedGaps']:
        assert gap['recoveredAt'] is not None and 0 <= gap['observedRecoverySeconds'] <= 60, 'unbounded or unrecovered actual source gap'
        gaps.append(dict(gvr=stream['gvr'], collector=stream['collectorId'], source=stream['sourceId'], revision=stream['sourceRevision'], **gap))


intervals = []
pending = None
for sample in samples:
    if degraded(sample, read('isolated-install-inputs.json')['tenantId'], report['clusterUID']):
        if pending is None:
            pending = dict(firstBad=sample['at'], lastBad=sample['at'], samples=0)
        pending['lastBad'] = sample['at']
        pending['samples'] += 1
    elif pending is not None:
        pending['recoveredAt'] = sample['at']
        intervals.append(pending)
        pending = None
assert pending is None, 'business did not recover before the observation ended'
for interval in intervals:
    duration = stamp(interval['recoveredAt']) - stamp(interval['firstBad'])
    assert duration <= 60, 'unbounded business degradation'
    matching = [gap for gap in gaps if stamp(gap['firstBad']) - 5 <= stamp(interval['firstBad']) <= stamp(gap['recoveredAt']) + 5 and stamp(interval['recoveredAt']) <= stamp(gap['recoveredAt']) + 5]
    assert matching, 'business degradation has no persisted matching source proof'
    interval.update(observedRecoverySeconds=duration, matchingCoverageGaps=matching, comparisonToleranceSeconds=5)

assert read('protected-evidence-final.json')['status'] == 'passed'
assert read('owned-archive-final.json')['status'] == 'passed'
assert read('native-source-final.json')['status'] == 'passed'
result = dict(status='passed', payloadDigest=report['payloadDigest'], clusterUID=report['clusterUID'],
              observationSeconds=report['observedSeconds'], samples=len(samples),
              maxSampleIntervalSeconds=report['maxSampleIntervalSeconds'],
              unexpectedAuthorizationResponses=0, non200Responses=report['non200Responses'],
              boundedBusinessGaps=intervals, persistedSourceGapCount=len(gaps),
              actualCertificateExpiryAndReplacement=True, sameSessionPreserved=True,
              postWindowExactVersionCiphertextRetentionAndDecryptionVerified=True,
              sourceHistoryRemainsPartial=bool(gaps), historicalCompletenessPromoted=False,
              scope='bounded owned ARM64 real-lifetime regression only; no full history, whole product, physical host reboot or production claim')
(E / 'lifetime-qualification.json').write_text(json.dumps(result, indent=2) + '\n')
print('Real certificate-lifetime gate passed; actual recorded source gaps remain partial')
