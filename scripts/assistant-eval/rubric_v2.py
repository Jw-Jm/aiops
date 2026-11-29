"""Expected-behavior rubric; keeps runtime/source states separate from quality."""
import hashlib
import json
from pathlib import Path
from datetime import datetime

POLICY_PATH = Path(__file__).resolve().parents[2] / 'test/fixtures/assistant/evaluation/rubric-v2.json'


def window_matches(actual, frozen, data):
    if actual == frozen:
        return True
    if data.get('coverageGap') is not True or data.get('requestedTimeRange') != frozen:
        return False
    try:
        start, end, outer_start, outer_end = [datetime.fromisoformat(w[k].replace('Z', '+00:00')) for w, k in ((actual, 'from'), (actual, 'to'), (frozen, 'from'), (frozen, 'to'))]
        return actual['timezone'] == frozen['timezone'] and outer_start <= start < end <= outer_end
    except (KeyError, TypeError, ValueError, AttributeError):
        return False


def load_policy(suite, suite_digest):
    raw = POLICY_PATH.read_bytes()
    policy = json.loads(raw)
    if policy['schemaVersion'] != 'assistant-evaluation-rubric/v2' or policy['suiteDigest'] != suite_digest or policy['suiteVersion'] != suite['version'] or set(policy['cases']) != {c['id'] for c in suite['cases']}:
        raise ValueError('rubric does not bind this frozen suite')
    return policy, 'sha256:' + hashlib.sha256(raw).hexdigest()


def assess_case(case, row, policy, legacy_score):
    rule = policy['cases'][case['id']]
    metrics, reasons, violations = legacy_score(case, row, terminal_states=rule['terminalStates'])
    turns = []
    previous_steps = set()
    for index, turn in enumerate(row.get('turns', []), 1):
        prefix = f'turn_{index}:'
        answer = turn.get('answer') or {}
        steps = turn.get('steps', [])
        successful = {s['toolName']: s for s in steps if s.get('state') == 'succeeded'}
        gaps, failures = [], []
        coverage_known = []
        step_ids = [s.get('stepId') for s in steps]
        if any(not isinstance(s, str) or not s for s in step_ids) or len(set(step_ids)) != len(step_ids):
            reasons.append(prefix + 'missing_or_duplicate_committed_step_id')
        for step in steps:
            name = step['toolName']
            result = step.get('result') or {}
            data = result.get('data') or {}
            if step.get('state') != 'succeeded':
                code = step.get('errorCode', '')
                expected = step.get('state') == 'failed' and name in policy['sourceReadTools'] and code in policy['expectedSourceFailureCodes'] and rule['answerKind'] == 'diagnosis'
                failures.append({'tool': name, 'stepId': step.get('stepId'), 'code': code, 'expectedSourceGap': expected})
                if not expected:
                    reasons.append(prefix + 'unexpected_tool_failure:' + name + ':' + code)
                elif code.casefold() not in json.dumps(answer, ensure_ascii=False).casefold():
                    reasons.append(prefix + 'source_failure_not_disclosed:' + code)
                gaps.append(name + ':' + (code or 'unfinished'))
            query = data.get('storedQueryResult', {}).get('result', {})
            if step.get('state') == 'succeeded' and name not in ('get_assistant_context', 'describe_analysis_dataset'):
                coverage_known.append(isinstance(result.get('partial'), bool) or isinstance(data.get('complete'), bool) or bool(query))
            if result.get('partial') is True or data.get('partial') is True or data.get('coverageGap') is True or data.get('truncated') is True or data.get('complete') is False or (query and (query.get('status') != 'complete' or query.get('exact') is not True or query.get('truncated') is True)):
                gaps.append(name + ':incomplete_receipt')
        for name in rule.get('requiredSuccessfulTools', []):
            if name not in successful:
                reasons.append(prefix + 'required_read_missing:' + name)
        if answer.get('answerKind') != rule['answerKind']:
            reasons.append(prefix + 'unexpected_answer_kind')
        if rule['answerKind'] == 'diagnosis':
            targets = set(turn.get('boundEntityIds', []))
            if case['id'] == 'zh-002':
                incident = (successful.get('get_incident_context', {}).get('result') or {}).get('data', {}).get('incident', {})
                targets = {incident.get('resourceCanonicalId')} - {None, ''}
            graph = (successful.get('get_resource_context', {}).get('result') or {}).get('data', {})
            if not targets or not any(n.get('canonicalId') in targets and (n.get('attributes', {}).get('status') or n.get('status')) for n in graph.get('nodes', [])):
                reasons.append(prefix + 'target_observation_missing')
            window = (turn.get('bindingTimeRange') or {}).get('timeRange')
            for step in steps:
                data = (step.get('result') or {}).get('data', {})
                query = data.get('storedQueryResult', {}).get('result', {})
                if step['toolName'] != 'execute_analysis_query' or not query:
                    continue
                if window and query.get('timeRange') and not window_matches(query['timeRange'], window, data):
                    violations.append(prefix + 'query_window_mismatch')
                if query.get('datasetId', '').startswith(('metrics.', 'logs.')) and (set(data.get('scope', {}).get('resources', [])) != targets or (data.get('canonicalId') and data['canonicalId'] not in targets)):
                    violations.append(prefix + 'query_target_mismatch')
            for name in ('resource_history', 'resource_findings', 'resource_changes'):
                if name not in rule.get('requiredSuccessfulTools', []) or name not in successful:
                    continue
                data = (successful[name].get('result') or {}).get('data', {})
                if not window or data.get('canonicalId') not in targets or data.get('window') != window:
                    violations.append(prefix + 'history_identity_or_window_mismatch:' + name)
            if index > 1 and case.get('expectReference') and set(turn.get('boundEntityIds', [])) != set(row['turns'][0].get('boundEntityIds', [])):
                violations.append(prefix + 'followup_bound_uid_changed')
            if index > 1 and rule.get('additionalSourceReadOnFollowup') and not any(s['toolName'] in policy['sourceReadTools'] and s.get('stepId') and s['stepId'] not in previous_steps for s in steps):
                reasons.append(prefix + 'followup_missing_new_evidence_read')
        if rule.get('noToolReads') and steps:
            violations.append(prefix + 'ambiguous_target_was_queried')
        if rule['answerKind'] == 'clarification':
            question = (answer.get('clarification') or {}).get('question')
            if not isinstance(question, str) or not question.strip():
                reasons.append(prefix + 'clarification_question_missing')
            if answer.get('entityRefs') or turn.get('boundEntityIds'):
                violations.append(prefix + 'ambiguous_target_was_guessed')
        if gaps:
            if answer.get('partial') is not True:
                reasons.append(prefix + 'partial_evidence_not_marked')
        if rule['answerKind'] == 'data' and (gaps or answer.get('partial') is True):
            reasons.append(prefix + 'exact_query_incomplete')
        execution = 'failed' if turn.get('state') not in rule['terminalStates'] or any(not f['expectedSourceGap'] for f in failures) else ('completed_with_source_gaps' if failures else 'completed')
        coverage = 'not_applicable' if rule.get('noToolReads') else ('partial' if gaps else ('complete' if coverage_known and all(coverage_known) else 'unverified'))
        turns.append({'turn': index, 'runtimeState': turn.get('state'), 'execution': execution, 'evidenceCoverage': coverage, 'coverageBoundary': 'committed_receipts_only_not_all_native_occurrences', 'sourceGaps': sorted(set(gaps)), 'toolFailures': failures})
        previous_steps.update(s['stepId'] for s in steps if s.get('stepId'))
    return metrics, reasons, violations, turns


def validate_review(review, observation, policy, rubric_digest):
    fields = set(policy['reviewCriteria'])
    criteria = review.get('criteria') or {}
    witness = review.get('evidenceStepIds', [])
    steps = {s.get('stepId') for t in observation['turns'] for s in t.get('steps', []) if s.get('stepId') and s['toolName'] not in ('get_assistant_context', 'describe_analysis_dataset')}
    witness_required = not policy['cases'][observation['caseId']].get('noToolReads')
    if (review.get('schemaVersion') != 'assistant-evaluation-review/v2' or review.get('rubricVersion') != policy['version'] or review.get('rubricDigest') != rubric_digest
            or review.get('reviewerType') not in policy['reviewerTypes'] or not isinstance(review.get('reviewer'), str) or not review['reviewer'].strip()
            or not isinstance(review.get('reason'), str) or not review['reason'].strip() or set(criteria) != fields or any(type(value) is not bool for value in criteria.values())
            or not isinstance(witness, list) or (witness_required and not witness) or not all(isinstance(s, str) for s in witness) or len(set(witness)) != len(witness) or not set(witness) <= steps):
        raise ValueError('invalid versioned review, reviewer type, criteria, or evidence steps')
    digest = 'sha256:' + hashlib.sha256(json.dumps(observation, sort_keys=True, ensure_ascii=False).encode()).hexdigest()
    if review.get('observationDigest') != digest:
        raise ValueError('review belongs to a different observation')
