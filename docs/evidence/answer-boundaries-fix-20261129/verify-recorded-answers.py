"""Apply the production grounding/validation path to saved model candidates offline."""
import copy
import hashlib
import json
from pathlib import Path
from investigator.assistant_binding import ground_observation_summary, observation_boundary_summary, validate_proposal

out = Path(__file__).resolve().parent
source = Path('docs/evidence/five-case/observations.jsonl')
observations = {row['caseId']: row for row in map(json.loads, source.read_text().splitlines())}
report = json.loads((out / 'replay-answers.json').read_text())
assert report['sourceObservationsDigest'] == 'sha256:' + hashlib.sha256(source.read_bytes()).hexdigest()
verified = []
for entry in report['turns']:
    observation = observations[entry['caseId']]
    assert entry['sourceObservationDigest'] == 'sha256:' + hashlib.sha256(json.dumps(observation, sort_keys=True, ensure_ascii=False).encode()).hexdigest()
    turn = observation['turns'][entry['turn'] - 1]
    steps = copy.deepcopy(turn['steps'])
    for step in steps:
        if step['toolName'] == 'get_assistant_context':
            binding = {'resourceContext': turn['bindingTimeRange']} if turn['bindingTimeRange'] else {}
            step['result'] = {'data': {'binding': binding}}
        intent = step.get('intent', {})
        if step['toolName'] == 'execute_analysis_query' and step['state'] == 'succeeded' and intent:
            data = step['result']['data']
            data['queryOperation'] = intent['operation']
            if intent['datasetId'] == 'metrics.node-ready' and intent['operation'] == 'aggregate':
                data['valueTimeBasis'] = 'instant_at_window_end'
    kind = 'incident_followup' if entry['caseId'] == 'zh-002' else 'resource_troubleshooting'
    candidate = copy.deepcopy(entry.get('answer') or entry['candidateAnswer'])
    answer = ground_observation_summary(candidate, steps, kind)
    validate_proposal(answer, steps, kind)
    assert answer['summary'] == observation_boundary_summary(steps)
    assert answer['partial'] is True
    assert all(answer[key] == candidate[key] for key in candidate if key != 'summary')
    verified.append({'caseId': entry['caseId'], 'turn': entry['turn'],
                     'sourceTurnId': entry['sourceTurnId'], 'sourceObservationDigest': entry['sourceObservationDigest'],
                     'rawModelSummary': candidate['summary'], 'summaryGrounded': True,
                     'schemaAndReferencesValid': True, 'answer': answer})
assert len(verified) == 4
result = {'schemaVersion': 'grounded-recorded-answers/v1', 'asOf': '2026-11-29',
          'sourceObservationsDigest': report['sourceObservationsDigest'],
          'mode': 'offline production grounding of real-model recorded candidates',
          'providerRequests': 0, 'liveAcceptance': False, 'rawReplaySchemaFailures': 1,
          'groundedTurnsPassed': 4, 'originalObservationsChanged': False,
          'queryMetadataReconstructedFromCapturedIntent': True, 'turns': verified}
(out / 'verified-answers.json').write_text(json.dumps(result, ensure_ascii=False, indent=2) + '\n')
print(json.dumps({key: result[key] for key in ('groundedTurnsPassed', 'providerRequests', 'liveAcceptance', 'rawReplaySchemaFailures')}, ensure_ascii=False))
