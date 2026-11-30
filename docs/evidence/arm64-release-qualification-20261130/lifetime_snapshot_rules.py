"""Qualify observed bounded snapshot staleness, without asserting its internal cause."""
import copy
import datetime as dt

from lifetime_response_rules import degraded


def stamp(value):
    return dt.datetime.fromisoformat(value.replace('Z', '+00:00')).timestamp()


def stream_key(row):
    return row[0], row[1], row[2], row[3], row[9]


def assess(before, partial, recovered, coverage_rows, expected_streams, durable_retirements, tenant, cluster):
    assert not degraded(before, tenant, cluster)
    assert degraded(partial, tenant, cluster)
    assert not degraded(recovered, tenant, cluster)
    assert 0 < stamp(partial['at']) - stamp(before['at']) <= 5
    assert 0 < stamp(recovered['at']) - stamp(partial['at']) <= 5, 'not recovered in the next bounded sample'
    bodies = [x['resource']['body'] for x in (before, partial, recovered)]
    metas = [x['meta'] for x in bodies]
    at = stamp(metas[1]['collectedAt'])
    assert stamp(metas[0]['collectedAt']) < at < stamp(metas[2]['collectedAt'])
    assert stamp(metas[2]['collectedAt']) - at <= 5
    assert metas[0]['freshness'] == metas[2]['freshness'] == 'fresh' and metas[1]['freshness'] == 'stale'
    ids = [[r['canonicalId'] for r in b['data']] for b in bodies]
    assert ids[0] == ids[1] == ids[2], 'published resource identity changed'
    revisions = [m['graphRevision'] for m in metas]
    assert revisions[0]['ownerEpoch'] == revisions[1]['ownerEpoch'] == revisions[2]['ownerEpoch']
    assert revisions[0]['graphGeneration'] < revisions[1]['graphGeneration'] < revisions[2]['graphGeneration'], 'no observed generation progress'
    latest = {}
    for row in coverage_rows:
        if stamp(row[4]) <= at:
            key = stream_key(row)
            assert key in expected_streams, 'foreign or changed collection identity'
            if key not in latest or stamp(row[4]) > stamp(latest[key][4]):
                latest[key] = row
    assert set(latest) == set(expected_streams), 'missing prior stream checkpoint'
    for row in latest.values():
        assert row[5] is True and row[6] is True and row[7] is False
        assert row[8] in ('state', 'heartbeat') and row[10] and row[11]
        assert 0 <= at - stamp(row[4]) <= 35, 'checkpoint not contemporaneous'
        assert stamp(row[10]) <= stamp(row[4]) and stamp(row[11]) <= stamp(row[4])
        assert 0 <= at - stamp(row[11]) <= 45, 'probe not contemporaneous'
    bindings = {(key[2], key[3], key[4]) for key in expected_streams}
    assert durable_retirements, 'no durable contemporaneous production evidence'
    for row in durable_retirements:
        assert row['canonical_id'].startswith(f'k8s+v1://{tenant}/{cluster}/')
        assert (row['source_id'], row['source_revision'], row['source_scope_digest']) in bindings
        assert stamp(metas[0]['collectedAt']) < stamp(row['deleted_at']) <= at
        assert stamp(row['observed_at']) <= stamp(row['deleted_at'])
        assert row['observation_id'] and row['resource_version'] and row['projection_bytes'] > 0
    return dict(kind='bounded_published_snapshot_staleness', beforeAt=before['at'], partialAt=partial['at'], recoveredAt=recovered['at'],
                responseCollectedAt=metas[1]['collectedAt'], revisions=revisions, canonicalIds=ids[1],
                priorHealthySourceStreams=len(latest), contemporaneousDurableRetirements=len(durable_retirements),
                maxCheckpointAgeSeconds=max(at - stamp(row[4]) for row in latest.values()),
                maxProbeAgeSeconds=max(at - stamp(row[11]) for row in latest.values()),
                exactInternalCauseCaptured=False, inferredExplanation='compatible with existing immutable-generation rebuild behavior; the rebuilding flag was not captured',
                historicalCompletenessPromoted=False)


def self_check():
    def sample(second, generation, stale=False):
        at = f'2026-11-30T12:00:{second:02d}+00:00'
        return dict(at=at, capability=dict(status=200, body=dict(data=dict(schemaVersion='platform-capabilities/v1', apiReady=True, graphReady=True, sourceDegraded=False))),
                    resource=dict(status=200, body=dict(data=[dict(canonicalId='k8s+v1://t/c/core/Pod/u', tenantId='t', scope='c')],
                                                       meta=dict(schemaVersion='resource-graph/v2', collectedAt=at, graphRevision=dict(ownerEpoch=1, graphGeneration=generation),
                                                                 partial=stale, freshness='stale' if stale else 'fresh', degradedSources=['kubernetes'] if stale else [], warnings=['source_continuity_unverified'] if stale else []))))
    row = ['core/v1/pods', 'collector', 'source', 1, '2026-11-30T12:00:09+00:00', True, True, False, 'heartbeat', 'sha256:' + 'a' * 64, '2026-11-30T12:00:00+00:00', '2026-11-30T12:00:08+00:00']
    retirement = dict(canonical_id='k8s+v1://t/c/core/Event/e', source_id='source', source_revision=1, source_scope_digest=row[9], deleted_at='2026-11-30T12:00:10+00:00', observed_at='2026-11-30T11:59:00+00:00', observation_id='observation', resource_version='rv', projection_bytes=42)
    arguments = [sample(6, 1), sample(10, 2, True), sample(14, 3), [row], {stream_key(row)}, [retirement], 't', 'c']
    assert assess(*arguments)['exactInternalCauseCaptured'] is False
    kinds = ('no_generation', 'owner_changed', 'identity_changed', 'not_recovered', 'late_recovery', 'missing_checkpoint', 'stale_checkpoint', 'future_checkpoint', 'stale_probe', 'future_probe', 'bad_health', 'foreign_source', 'foreign_identity', 'missing_facts', 'future_fact', 'foreign_fact')
    for kind in kinds:
        args = copy.deepcopy(arguments)
        if kind == 'no_generation': args[1]['resource']['body']['meta']['graphRevision']['graphGeneration'] = 1
        elif kind == 'owner_changed': args[1]['resource']['body']['meta']['graphRevision']['ownerEpoch'] = 2
        elif kind == 'identity_changed': args[1]['resource']['body']['data'][0]['canonicalId'] += '-other'
        elif kind == 'not_recovered': args[2] = sample(14, 3, True)
        elif kind == 'late_recovery': args[2] = sample(16, 3)
        elif kind == 'missing_checkpoint': args[3] = []
        elif kind == 'stale_checkpoint': args[3][0][4] = '2026-11-30T11:59:00+00:00'
        elif kind == 'future_checkpoint': args[3][0][4] = '2026-11-30T12:00:11+00:00'
        elif kind == 'stale_probe': args[3][0][11] = '2026-11-30T11:59:00+00:00'
        elif kind == 'future_probe': args[3][0][11] = '2026-11-30T12:00:11+00:00'
        elif kind == 'bad_health': args[3][0][7] = True
        elif kind == 'foreign_source': args[3][0][2] = 'foreign'
        elif kind == 'foreign_identity': args[3][0][1] = 'foreign'
        elif kind == 'missing_facts': args[5] = []
        elif kind == 'future_fact': args[5][0]['deleted_at'] = '2026-11-30T12:00:11+00:00'
        else: args[5][0]['source_id'] = 'foreign'
        try:
            assess(*args)
        except AssertionError:
            continue
        raise AssertionError('unsafe snapshot evidence accepted: ' + kind)


if __name__ == '__main__':
    self_check()
    print('Published snapshot staleness rules passed positive case and sixteen rejection checks')
