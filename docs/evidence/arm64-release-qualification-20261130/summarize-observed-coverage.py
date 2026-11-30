#!/usr/bin/env python3
"""Summarize actual recorded source gaps; never infer complete history from heartbeats."""
import datetime
import hashlib
import json
import os
from pathlib import Path
import subprocess
import uuid

E = Path(__file__).resolve().parent
ROOT = E.parents[2]
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-final'
owner = json.loads((P / 'owner.json').read_text())
tenant = str(uuid.UUID(json.loads((ROOT / 'artifacts/current-release/resume-20261130/business-values.json').read_text())['humanAuth']['tenantId']))
ENV = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
K = ['kubectl', '--context', 'kind-' + owner['name'], '-n', 'ops-system']
start = datetime.datetime.fromisoformat(json.loads((E / 'certificate-lifetime-observation.json').read_text())['startedAt'])
end = datetime.datetime.fromisoformat(json.loads((E / 'certificate-lifetime-observation.json').read_text())['endedAt'])
assert (end-start).total_seconds() >= 5400, 'retain the original ninety-minute observation horizon'
cluster = json.loads(subprocess.check_output(K[:-2] + ['get', 'namespace', 'kube-system', '-o', 'json'], env=ENV))
assert cluster['metadata']['uid'] == owner['clusterUID']

def gaps(rows):
    out = []
    pending = None
    for at, healthy in rows:
        if not healthy:
            if pending is None:
                pending = dict(firstBad=at, lastBad=at)
            pending['lastBad'] = at
        elif pending is not None:
            pending.update(recoveredAt=at)
            out.append(pending)
            pending = None
    if pending is not None:
        pending['recoveredAt'] = None
        out.append(pending)
    return out
assert gaps([(1, True), (2, False), (3, False), (4, True)]) == [dict(firstBad=2, lastBad=3, recoveredAt=4)]
assert gaps([(1, False)]) == [dict(firstBad=1, lastBad=1, recoveredAt=None)]
assert gaps([(1, True)]) == []

sql = f"""SELECT coalesce(json_agg(json_build_array(gvr,collector_id,source_id,source_revision,
observed_at,watch_connected,watch_continuous,has_error,checkpoint_kind,source_scope_digest,
last_list_at,last_probe_at) ORDER BY observed_at),'[]'::json)
FROM platform.resource_observation_coverage WHERE tenant_id='{tenant}'
AND checkpoint_kind!='legacy' AND observed_at BETWEEN '{start.isoformat()}' AND '{end.isoformat()}'"""
raw = subprocess.check_output(K + ['exec', 'ops-postgresql-0', '--', 'psql', '-U', 'ops_bootstrap', '-d', 'ops', '-At', '-c', sql], env=ENV)
(E / 'coverage-checkpoints.json').write_bytes(raw)
rows = json.loads(raw)
assert rows
streams = {}
for row in rows:
    gvr, collector, source, revision, at, connected, continuous, error, kind, digest, listed, probe = row
    assert collector and digest.startswith('sha256:') and len(digest) == 71
    key = (gvr, collector, source, revision, digest)
    healthy = connected and continuous and not error and kind != 'stop' and listed is not None and probe is not None
    streams.setdefault(key, []).append((datetime.datetime.fromisoformat(at.replace('Z', '+00:00')), healthy))
results = []
for (gvr, collector, source, revision, digest), values in sorted(streams.items()):
    intervals = []
    for gap in gaps(values):
        intervals.append(dict(firstBad=gap['firstBad'].isoformat(), lastBad=gap['lastBad'].isoformat(),
                              recoveredAt=gap['recoveredAt'].isoformat() if gap['recoveredAt'] else None,
                              observedRecoverySeconds=(gap['recoveredAt']-gap['firstBad']).total_seconds() if gap['recoveredAt'] else None))
    results.append(dict(gvr=gvr, collectorId=collector, sourceId=source, sourceRevision=revision,
                        sourceScopeDigest=digest, checkpoints=len(values), firstAt=values[0][0].isoformat(),
                        lastAt=values[-1][0].isoformat(), initialMarginSeconds=(values[0][0]-start).total_seconds(),
                        finalMarginSeconds=(end-values[-1][0]).total_seconds(),
                        maxRecordedCheckpointGapSeconds=max(((b[0]-a[0]).total_seconds() for a,b in zip(values,values[1:])), default=0),
                        unhealthyCheckpoints=sum(not value[1] for value in values), recordedGaps=intervals))
record = dict(status='read_only_observation_with_recorded_gaps', clusterUID=owner['clusterUID'],
              windowStart=start.isoformat(), windowEnd=end.isoformat(), elapsedSeconds=(end-start).total_seconds(),
              checkpoints=len(rows), streams=results, sourceHasRecordedGaps=any(r['recordedGaps'] for r in results),
              rawQueryResultSHA256='sha256:'+hashlib.sha256(raw).hexdigest(), query=sql,
              historicalCompletenessPromoted=False, databaseOrSourceModified=False,
              scope='privileged read-only diagnostic oracle; active checkpoint production and recorded reconnect intervals only; not user history API acceptance or complete status/events/metrics/logs/relations coverage')
(E / 'observed-coverage-window-summary.json').write_text(json.dumps(record, indent=2) + '\n')
print('Observed coverage streams:', len(results), '; checkpoints:', len(rows), '; historical completeness not promoted')
