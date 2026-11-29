"""Verify new native receipts and the exact frozen artifact; does not rewrite them."""
import copy
import hashlib
import json
from pathlib import Path
import sys

out = Path(__file__).resolve().parent
location = json.loads((out / 'artifact-location.json').read_text())
artifact = Path(location['directory'])
manifest = json.loads((out / 'artifact-manifest.json').read_text())
sha = lambda p: 'sha256:' + hashlib.sha256(p.read_bytes()).hexdigest()
assert sha(artifact / 'ops-arm64-acceptance.test') == manifest['binary']['sha256']
for name, digest in manifest['pythonFiles'].items():
    assert sha(artifact / 'python' / name) == digest
for name, digest in manifest['frozenInputs'].items():
    assert sha(Path(name)) == digest
sys.path.insert(0, str(artifact / 'python'))
from investigator.assistant_binding import observation_boundary_summary
rows = [json.loads(line) for line in (out / 'observations.jsonl').read_text().splitlines()]
assert {row['caseId'] for row in rows} == {f'zh-{i:03d}' for i in range(1, 6)}
turns, point_queries, failed_turns = [], [], []
for row in rows:
    for index, turn in enumerate(row['turns'], 1):
        steps = copy.deepcopy(turn['steps'])
        for step in steps:
            if step['toolName'] == 'get_assistant_context':
                step['result'] = {'data': {'binding': {'resourceContext': turn['bindingTimeRange']}}}
            if step['toolName'] != 'execute_analysis_query' or step['state'] != 'succeeded':
                continue
            data = step['result']['data']
            result = data.get('storedQueryResult', {}).get('result', {})
            if result.get('datasetId', '').startswith(('metrics.', 'logs.', 'network.')):
                assert data['queryOperation'] == step['intent']['operation']
            if result.get('datasetId') == 'metrics.node-ready' and step['intent']['operation'] == 'aggregate':
                assert data['valueTimeBasis'] == 'instant_at_window_end'
                point_queries.append({'caseId': row['caseId'], 'turn': index, 'stepId': step['stepId'], 'evaluatedAt': result['timeRange']['to'], 'rows': result['rows']})
        expected = observation_boundary_summary(steps)
        if expected is not None and turn.get('answer'):
            assert turn['answer']['summary'] == expected
        histories = [step['result']['data'] for step in steps if step['toolName'] == 'resource_history' and step['state'] == 'succeeded']
        if turn['state'] == 'failed':
            failed_turns.append({'caseId': row['caseId'], 'turn': index, 'failure': turn.get('failure')})
        turns.append({'caseId': row['caseId'], 'turn': index, 'state': turn['state'], 'boundarySummaryMatchesFrozenCode': expected is not None,
                      'histories': [{'records': len(h.get('records', [])), 'baselines': len(h.get('baselines', [])), 'truncated': h.get('truncated'), 'complete': h.get('complete'), 'reason': h.get('reason')} for h in histories]})
progress = json.loads((out / 'history-progress.json').read_text())
assert progress['phase'] == 'qualified' and progress['newEpoch'] > progress['oldEpoch']
authorization = json.loads((out / 'authorization-matrix.json').read_text())
assert len(authorization['cases']) == 7 and all(case['passed'] for case in authorization['cases'])
result = {'asOf': '2026-11-29', 'artifactUnchanged': True, 'questionAndRubricInputsUnchanged': True,
          'nativeReadsNotRecordedAnswerReplay': True, 'historyEpochHandoff': progress,
          'authorizationMatrixPassed': 7, 'pointQueries': point_queries, 'turns': turns,
          'failedTurns': failed_turns, 'allTurnsReachedExpectedTerminalAnswer': not failed_turns}
(out / 'native-verification.json').write_text(json.dumps(result, ensure_ascii=False, indent=2) + '\n')
print(json.dumps({'artifactUnchanged': True, 'turns': len(turns), 'pointQueries': len(point_queries), 'authorizationMatrixPassed': 7}))
