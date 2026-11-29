"""Bounded answer-only replay of attempt-08; no MCP, Job or environment writes."""
import argparse
import copy
import hashlib
import json
from pathlib import Path
import urllib.error
import urllib.request

from investigator.assistant_binding import committed_reads, messages, model_tool_result, output_schema_for_steps, validate_proposal

root = Path.cwd()
out = Path(__file__).resolve().parent
parser = argparse.ArgumentParser(); parser.add_argument('--retry-failed', action='store_true'); args = parser.parse_args()
previous_path = out / 'replay-answers.json'
previous = json.loads(previous_path.read_text()) if args.retry_failed else None
assert previous is not None or not previous_path.exists(), 'Preserve previous paid replay before retrying'
if previous is not None:
    archive = out / 'attempt-01-replay'; archive.mkdir(exist_ok=True)
    assert not (archive / 'replay-answers.json').exists()
    previous_path.rename(archive / 'replay-answers.json')
    (out / 'replay.log').rename(archive / 'replay.log')
observations = root / 'docs/evidence/five-case/observations.jsonl'
suite = json.loads((root / 'test/fixtures/assistant/evaluation/acceptance-v1.json').read_text())
cases = {case['id']: case for case in suite['cases']}
config = json.loads((Path.home() / '.config/ops/credentials/deepseek-acceptance.json').read_text())
endpoint = config['baseURL'].rstrip('/')
if not endpoint.endswith('/v1'):
    endpoint += '/v1'
report = {'schemaVersion': 'recorded-answer-replay/v1', 'asOf': '2026-11-29',
          'sourceObservationsDigest': 'sha256:' + hashlib.sha256(observations.read_bytes()).hexdigest(),
          'model': config['model'], 'replayOnly': True, 'liveAcceptance': False,
          'mcpOrJobExecuted': False, 'originalObservationsModified': False,
          'reconstructedMetadata': 'queryOperation/valueTimeBasis from captured QueryIntent, matching the new HTTP handler; context from exported frozen fields',
          'maximumProviderRequestsThisRun': 4, 'providerRequestsThisRun': 0, 'retainedTurnsFromPriorReplay': 0, 'turns': []}
for line in observations.read_text().splitlines():
    observation = json.loads(line)
    case_id = observation['caseId']
    if case_id not in ('zh-002', 'zh-003', 'zh-004'):
        continue
    for index, turn in enumerate(observation['turns']):
        retained = next((entry for entry in previous['turns'] if entry['caseId'] == case_id and entry['turn'] == index + 1 and entry['schemaValid']), None) if previous else None
        if retained:
            report['turns'].append(retained)
            report['retainedTurnsFromPriorReplay'] += 1
            continue
        steps = copy.deepcopy(turn['steps'])
        context = {'message': cases[case_id]['messages'][index], 'requestedAt': turn['requestedAt'],
                   'binding': {'timezone': 'Asia/Shanghai', 'resourceContext': turn['bindingTimeRange']},
                   'requestedTimeRange': turn['requestedTimeRange'],
                   'history': [{'role': 'assistant', 'content': earlier['answer']} for earlier in observation['turns'][:index]]}
        if context['binding']['resourceContext'] is None:
            context['binding'].pop('resourceContext')
        for step in steps:
            if step['toolName'] == 'get_assistant_context':
                step['result'] = {'tool': 'get_assistant_context', 'state': 'succeeded', 'data': context}
            intent = step.get('intent', {})
            if step['toolName'] == 'execute_analysis_query' and step['state'] == 'succeeded' and intent:
                data = step['result']['data']
                data['queryOperation'] = intent['operation']
                if intent['datasetId'] == 'metrics.node-ready' and intent['operation'] == 'aggregate':
                    data['valueTimeBasis'] = 'instant_at_window_end'
        job = {'schemaVersion': 'investigation-job/v3', 'jobId': turn['jobId'],
               'assistant': {'taskKind': cases[case_id]['task'], 'promptVersion': 'assistant/v1', 'resultSchemaVersion': 'assistant-answer/v1'}}
        prior = committed_reads(steps)
        prompt = messages(job, prior)
        schema = output_schema_for_steps(steps, cases[case_id]['task'])
        prompt.append({'role': 'system', 'content': 'Return exactly one JSON object matching this schema: ' + json.dumps(schema, separators=(',', ':'))})
        payload = {'model': config['model'], 'messages': prompt, 'response_format': {'type': 'json_object'}, 'max_tokens': 8192}
        request = urllib.request.Request(endpoint + '/chat/completions', data=json.dumps(payload).encode(), method='POST',
                    headers={'Content-Type': 'application/json', 'Authorization': 'Bearer ' + config['apiKey']})
        entry = {'caseId': case_id, 'turn': index + 1, 'sourceTurnId': turn['turnId'],
                 'sourceObservationDigest': 'sha256:' + hashlib.sha256(json.dumps(observation, sort_keys=True, ensure_ascii=False).encode()).hexdigest(),
                 'projectionCounts': [model_tool_result(item.get('tool'), item)['data'].get('returnedCounts') for item in prior if item.get('tool') in ('resource_history', 'resource_changes')]}
        report['providerRequestsThisRun'] += 1
        assert report['providerRequestsThisRun'] <= 4
        try:
            with urllib.request.urlopen(request, timeout=90) as response:
                result = json.load(response)
            entry['finishReason'] = result['choices'][0].get('finish_reason')
            entry['responseLength'] = len(result['choices'][0]['message']['content'])
            answer = json.loads(result['choices'][0]['message']['content'])
            entry['candidateAnswer'] = answer
            validate_proposal(answer, steps, cases[case_id]['task'])
            entry.pop('candidateAnswer')
            entry.update(answer=answer, schemaValid=True, usage=result.get('usage', {}))
        except urllib.error.HTTPError as error:
            entry.update(schemaValid=False, providerHTTPStatus=error.code)
        except Exception as error:
            entry.update(schemaValid=False, errorType=type(error).__name__)
        report['turns'].append(entry)
        (out / 'replay-answers.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
        print(json.dumps({'caseId': case_id, 'turn': index + 1, 'schemaValid': entry['schemaValid']}, ensure_ascii=False), flush=True)
assert len(report['turns']) == 4 and all(turn['schemaValid'] for turn in report['turns'])
