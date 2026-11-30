"""Only known source-continuity states may enter bounded-gap qualification."""
import copy


def degraded(sample, tenant, cluster):
    capability, resource = sample['capability'], sample['resource']
    # Normal watch renewal returns a valid 200 with stale/partial source meta.
    # Generic GRAPH_NOT_READY 503 cannot prove which internal dependency failed.
    assert capability.get('status') == resource.get('status') == 200, 'HTTP or transport failure is not a proven source gap'
    cap = capability['body']['data']
    assert cap.get('schemaVersion') == 'platform-capabilities/v1'
    assert cap.get('apiReady') is True, 'API readiness is independent of source continuity'
    assert type(cap.get('graphReady')) is bool and type(cap.get('sourceDegraded')) is bool
    body = resource['body']
    rows, meta = body.get('data'), body.get('meta')
    assert isinstance(rows, list) and rows and isinstance(meta, dict)
    assert meta.get('schemaVersion') == 'resource-graph/v2'
    assert type(meta.get('partial')) is bool
    assert meta.get('freshness') in ('fresh', 'stale')
    sources, warnings = meta.get('degradedSources'), meta.get('warnings')
    assert isinstance(sources, list) and set(sources) <= {'kubernetes'}
    assert isinstance(warnings, list) and set(warnings) <= {'scope_limited', 'source_continuity_unverified'}
    assert not meta['partial'] or bool(warnings), 'partial without a known explanation'
    for row in rows:
        assert row.get('tenantId') == tenant and row.get('scope') == cluster
        assert row.get('canonicalId', '').startswith(f'k8s+v1://{tenant}/{cluster}/')
    source_gap = meta['freshness'] == 'stale' or bool(sources) or 'source_continuity_unverified' in warnings
    if source_gap:
        assert meta['partial'] is True and sources == ['kubernetes'] and 'source_continuity_unverified' in warnings
    # Capability and resource reads are consecutive, so one may straddle a
    # genuine reconnect edge; every degraded sample still needs persisted proof.
    assert cap['graphReady'] is not cap['sourceDegraded']
    return source_gap or cap['sourceDegraded']


def self_check():
    valid = dict(capability=dict(status=200, body=dict(data=dict(schemaVersion='platform-capabilities/v1', apiReady=True, graphReady=True, sourceDegraded=False))),
                 resource=dict(status=200, body=dict(data=[dict(tenantId='tenant', scope='cluster', canonicalId='k8s+v1://tenant/cluster/core/Pod/uid')],
                                                    meta=dict(schemaVersion='resource-graph/v2', partial=True, freshness='fresh', degradedSources=[], warnings=['scope_limited']))))
    assert not degraded(valid, 'tenant', 'cluster'), 'scope-limited partial is healthy current coverage'
    source_gap = copy.deepcopy(valid)
    source_gap['capability']['body']['data'].update(graphReady=False, sourceDegraded=True)
    source_gap['resource']['body']['meta'].update(freshness='stale', degradedSources=['kubernetes'], warnings=['source_continuity_unverified'])
    assert degraded(source_gap, 'tenant', 'cluster')
    for kind in ('api_not_ready', 'capability_503', 'unknown_resource_503', 'scope_error_503', 'forbidden', 'invalid_schema', 'foreign_tenant', 'unknown_partial'):
        bad = copy.deepcopy(source_gap)  # Even simultaneous actual source gaps cannot excuse these failures.
        if kind == 'api_not_ready':
            bad['capability']['body']['data']['apiReady'] = False
        elif kind == 'capability_503':
            bad['capability']['status'] = 503
        elif kind in ('unknown_resource_503', 'scope_error_503'):
            bad['resource'] = dict(status=503, body=dict(schemaVersion='error-envelope/v2', code='UNKNOWN' if kind.startswith('unknown') else 'SOURCE_SCOPE_UNVERIFIED'))
        elif kind == 'forbidden':
            bad['resource']['status'] = 403
        elif kind == 'invalid_schema':
            bad['resource']['body']['meta']['schemaVersion'] = 'wrong/v1'
        elif kind == 'foreign_tenant':
            bad['resource']['body']['data'][0]['tenantId'] = 'foreign'
        else:
            bad = copy.deepcopy(valid)
            bad['resource']['body']['meta']['warnings'] = []
        try:
            degraded(bad, 'tenant', 'cluster')
        except AssertionError:
            continue
        raise AssertionError('unsafe response accepted: ' + kind)


if __name__ == '__main__':
    self_check()
    print('Lifetime response rules passed positive/partial and eight rejection checks')
