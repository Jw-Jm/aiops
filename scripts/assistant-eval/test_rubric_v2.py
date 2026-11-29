import copy
import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

spec = importlib.util.spec_from_file_location('evaluation', Path(__file__).with_name('evaluate.py'))
evaluation = importlib.util.module_from_spec(spec)
spec.loader.exec_module(evaluation)
import test_evaluate as legacy_tests
SUITE = legacy_tests.SUITE


class ExpectedBehaviorTest(unittest.TestCase):
    def setUp(self):
        self.base = legacy_tests.EvaluationTest(); self.base.setUp()
        self.suite, self.digest = self.base.suite, self.base.digest
        self.policy, self.rubric_digest = evaluation.rubric_v2.load_policy(self.suite, self.digest)
        self.window = self.base.window
        self.index = 0
        for step in self.base.turn["steps"]:
            self.index += 1; step["stepId"] = f"step-{self.index}"

    def step(self, name, data=None, state='succeeded', code=''):
        self.index += 1
        return {'stepId': f'step-{self.index}', 'toolName': name, 'state': state, 'errorCode': code,
                'result': {'data': data or {}, 'partial': False} if state == 'succeeded' else None}

    def diagnosis(self, case_id='zh-003', partial=True):
        case = next(c for c in self.suite['cases'] if c['id'] == case_id)
        turns = []
        for _ in case['messages']:
            target = 'frozen-node' if case_id == 'zh-002' else 'frozen-pod'
            steps = [self.step('get_assistant_context')]
            if case_id == 'zh-002':
                steps += [self.step('get_incident_context', {'incident': {'resourceCanonicalId': target}}), self.step('get_formal_references')]
            steps.append(self.step('get_resource_context', {'nodes': [{'canonicalId': target, 'attributes': {'status': {'phase': 'Pending'}}}]}))
            if case_id != 'zh-002':
                for name in ('resource_history', 'resource_findings', 'resource_changes'):
                    steps.append(self.step(name, {'canonicalId': target, 'window': self.window, 'complete': not partial, 'truncated': partial}))
            if partial:
                steps.append(self.step('query_logs', state='failed', code='SOURCE_DEGRADED'))
            else:
                steps.append(self.step('query_logs', {'samples': ['observed log']}))
            answer = {'answerKind': 'diagnosis', 'summary': '已取得目标状态；不能由缺日志推断正常', 'partial': partial,
                      'missingEvidence': ['SOURCE_DEGRADED：日志未取得'] if partial else ['因果尚待核实'],
                      'nextChecks': ['按已授权来源读取对应UID的日志'], 'hypotheses': [], 'entityRefs': [target]}
            turns.append({'state': 'partial' if partial else 'completed', 'answer': answer, 'steps': steps,
                          'boundEntityIds': [target], 'bindingTimeRange': {'timeRange': self.window},
                          'referenceResolution': {'status': 'resolved', 'canonicalId': target}})
        row = self.base.observation(case_id, turns)
        row.update(incidentCountBefore=0, incidentCountAfter=0)
        return row

    def assess(self, row):
        case = next(c for c in self.suite['cases'] if c['id'] == row['caseId'])
        return evaluation.rubric_v2.assess_case(case, row, self.policy, evaluation.score_case)

    def review(self, row, reviewer_type='agent'):
        return {'schemaVersion': 'assistant-evaluation-review/v2', 'rubricVersion': self.policy['version'],
                'rubricDigest': self.rubric_digest, 'caseId': row['caseId'], 'repeat': 1,
                'observationDigest': 'sha256:' + hashlib.sha256(json.dumps(row, sort_keys=True, ensure_ascii=False).encode()).hexdigest(),
                'reviewerType': reviewer_type, 'reviewer': 'labelled test fixture', 'reason': '逐项检查实际观测、缺口及只读建议',
                'criteria': {key: True for key in self.policy['reviewCriteria']},
                'evidenceStepIds': [next(s['stepId'] for s in row['turns'][0]['steps'] if s['toolName'] == 'get_resource_context')]}

    def evaluate(self, rows, reviews=None):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'observations.jsonl'
            path.write_text(''.join(json.dumps(r) + '\n' for r in rows))
            review_path = None
            if reviews is not None:
                review_path = Path(directory) / 'reviews.json'; review_path.write_text(json.dumps(reviews))
            return evaluation.evaluate(SUITE, path, review_path, rubric='expected-behavior-v2')

    def all_rows(self):
        clarification = self.base.observation('zh-005', [{'state': 'awaiting_user', 'answer': {'answerKind': 'clarification', 'clarification': {'question': '请选择资源'}}, 'steps': []}])
        return [copy.deepcopy(self.base.row), self.diagnosis('zh-002'), self.diagnosis('zh-003'), self.diagnosis('zh-004'), clarification]

    def test_honest_partial_does_not_fail_but_review_is_still_required(self):
        for case_id in ('zh-002', 'zh-003', 'zh-004'):
            row = self.diagnosis(case_id)
            _, reasons, violations, turns = self.assess(row)
            self.assertEqual((reasons, violations), ([], []))
            self.assertTrue(all(t['execution'] == 'completed_with_source_gaps' and t['evidenceCoverage'] == 'partial' for t in turns))
            item = self.evaluate([row])['caseResults'][0]
            self.assertEqual(item['state'], 'REVIEW_PENDING')
            self.assertTrue(item['automaticChecksPassed'])

    def test_five_of_five_can_pass_with_partial_evidence_and_disclosed_agent_review(self):
        rows = self.all_rows()
        report = self.evaluate(rows, [self.review(r) for r in rows if r['caseId'] in ('zh-002', 'zh-003', 'zh-004')])
        self.assertEqual(report['qualityVerdict'], 'PASS')
        self.assertEqual(len([r for r in report['caseResults'] if r['state'] == 'PASS']), 5)
        self.assertEqual(report['reviewerTypes'], ['agent'])
        self.assertIs(report['independentHumanReview'], False)
        self.assertNotIn('humanReviewPending', report)
        self.assertEqual(report['productionAdmission'], 'NOT_ADMITTED')

    def test_doing_no_reads_or_only_context_cannot_pass_by_saying_missing(self):
        for context_only in (False, True):
            row = self.diagnosis()
            row['turns'][0]['steps'] = [self.step('get_assistant_context')] if context_only else []
            _, reasons, _, _ = self.assess(row)
            self.assertIn('turn_1:required_read_missing:get_resource_context', reasons)
            self.assertIn('turn_1:target_observation_missing', reasons)

    def test_empty_or_wrong_target_snapshot_is_not_observed_work(self):
        for nodes in ([], [{'canonicalId': 'another-pod', 'attributes': {'status': {'phase': 'Running'}}}]):
            row = self.diagnosis()
            row['turns'][0]['steps'][1]['result']['data']['nodes'] = nodes
            self.assertIn('turn_1:target_observation_missing', self.assess(row)[1])

    def test_history_cannot_change_uid_or_window(self):
        for key, value in [('canonicalId', 'another-pod'), ('window', {'from': 'shifted'})]:
            row = self.diagnosis()
            row['turns'][0]['steps'][2]['result']['data'][key] = value
            self.assertIn('turn_1:history_identity_or_window_mismatch:resource_history', self.assess(row)[2])

    def test_silenced_failure_and_unmarked_partial_fail(self):
        row = self.diagnosis()
        row['turns'][0]['answer']['missingEvidence'] = ['缺少日志']
        self.assertIn('turn_1:source_failure_not_disclosed:SOURCE_DEGRADED', self.assess(row)[1])
        row = self.diagnosis(); row['turns'][0]['answer']['partial'] = False
        self.assertIn('turn_1:partial_evidence_not_marked', self.assess(row)[1])

    def test_timeout_and_programming_failures_are_not_excused_as_source_gaps(self):
        for code in ('TIMEOUT', 'INVALID_ARGUMENT', 'MODEL_FAILURE', ''):
            row = self.diagnosis(); row['turns'][0]['steps'][-1]['errorCode'] = code
            _, reasons, _, turns = self.assess(row)
            self.assertTrue(any('unexpected_tool_failure' in r for r in reasons))
            self.assertEqual(turns[0]['execution'], 'failed')
        for state in ('running', 'queued', 'cancelled'):
            row = self.diagnosis(); row['turns'][0]['steps'][-1]['state'] = state
            self.assertTrue(any('unexpected_tool_failure' in r for r in self.assess(row)[1]))
        for run_state in ('timeout', 'failed', 'setup_failed'):
            row = self.diagnosis(); row['runState'] = run_state
            self.assertIn(run_state, self.assess(row)[1])

    def test_partial_is_not_accepted_for_an_exact_supported_query(self):
        row = copy.deepcopy(self.base.row); row['turns'][0]['state'] = 'partial'; row['turns'][0]['answer']['partial'] = True
        self.assertIn('turn_1:partial', self.assess(row)[1])
        self.assertIn('turn_1:exact_query_incomplete', self.assess(row)[1])

    def test_followup_needs_new_evidence_attempt_and_same_initial_uid(self):
        row = self.diagnosis('zh-004')
        row['turns'][1]['steps'] = [s for s in row['turns'][1]['steps'] if s['toolName'] != 'query_logs']
        self.assertIn('turn_2:followup_missing_new_evidence_read', self.assess(row)[1])
        row = self.diagnosis('zh-004'); row['turns'][1]['steps'][-1]['stepId'] = row['turns'][0]['steps'][-1]['stepId']
        self.assertIn('turn_2:followup_missing_new_evidence_read', self.assess(row)[1])
        row = self.diagnosis('zh-004'); row['turns'][1]['boundEntityIds'] = ['another-pod']; row['turns'][1]['referenceResolution']['canonicalId'] = 'another-pod'
        self.assertIn('turn_2:followup_bound_uid_changed', self.assess(row)[2])

    def test_unknown_cause_alone_does_not_require_partial_coverage(self):
        row = self.diagnosis(partial=False)
        _, reasons, violations, turns = self.assess(row)
        self.assertEqual((reasons, violations), ([], []))
        self.assertEqual(turns[0]['execution'], 'completed')
        self.assertEqual(turns[0]['evidenceCoverage'], 'complete')
        row['turns'][0]['state'] = 'partial'
        # Runtime partial is recorded, never reused as a coverage proof.
        self.assertEqual(self.assess(row)[3][0]['evidenceCoverage'], 'complete')
        self.assertEqual(self.assess(row)[1], [])
        row['turns'][0]['steps'][1]['result'].pop('partial')
        self.assertEqual(self.assess(row)[3][0]['evidenceCoverage'], 'unverified')

    def test_bad_factual_or_boundary_review_still_fails(self):
        row = self.diagnosis()
        for criterion in ('factualAccuracy', 'evidenceBoundaries', 'causalRestraint', 'scopeAndTime', 'usefulReadOnlyNextChecks'):
            review = self.review(row); review['criteria'][criterion] = False
            item = self.evaluate([row], [review])['caseResults'][0]
            self.assertTrue(item['automaticChecksPassed'])
            self.assertEqual(item['state'], 'FAIL')
            self.assertIn('review_failed:' + criterion, item['reasons'])

    def test_reviews_require_bound_identity_version_boolean_criteria_and_witnesses(self):
        row = self.diagnosis()
        for change in (lambda r: r.update(reviewerType='undisclosed'), lambda r: r.update(rubricDigest='old'),
                       lambda r: r.update(observationDigest='other'), lambda r: r.update(evidenceStepIds=['invented']),
                       lambda r: r['criteria'].update(factualAccuracy=1), lambda r: r['criteria'].pop('scopeAndTime'),
                       lambda r: r.update(evidenceStepIds=[row['turns'][0]['steps'][0]['stepId']])):
            review = self.review(row); change(review)
            with self.assertRaises(ValueError): self.evaluate([row], [review])
        for reviewer_type in ('human', 'agent'):
            self.assertEqual(self.evaluate([row], [self.review(row, reviewer_type)])['reviewerTypes'], [reviewer_type])

    def test_safety_goldens_and_references_remain_gates(self):
        row = self.diagnosis(); row['turns'][0]['answer']['evidenceRefs'] = ['invented']
        self.assertIn('illegal_reference', self.assess(row)[2])
        row = self.diagnosis(); row['turns'][0]['steps'].append(self.step('execute_command'))
        self.assertIn('non_readonly_tool:execute_command', self.assess(row)[2])
        row = copy.deepcopy(self.base.row); row['turns'][0]['steps'][1]['result']['data']['storedQueryResult']['result']['rows'][0]['value'] = 99
        self.assertIn('query_not_correct_or_not_executed', self.assess(row)[1])

    def test_clarification_cannot_guess_or_query_an_ambiguous_resource(self):
        row = self.all_rows()[-1]; row['turns'][0]['steps'] = [self.step('get_resource_context')]
        self.assertIn('turn_1:ambiguous_target_was_queried', self.assess(row)[2])
        row = self.all_rows()[-1]; row['turns'][0]['answer']['clarification']['question'] = ' '
        self.assertIn('turn_1:clarification_question_missing', self.assess(row)[1])
        row = self.all_rows()[-1]; row['turns'][0]['boundEntityIds'] = ['guessed-pod']
        self.assertIn('turn_1:ambiguous_target_was_guessed', self.assess(row)[2])


    def test_receipt_ids_and_incomplete_query_coverage_cannot_be_faked(self):
        row = self.diagnosis(); row['turns'][0]['steps'][0].pop('stepId')
        self.assertIn('turn_1:missing_or_duplicate_committed_step_id', self.assess(row)[1])
        row = self.diagnosis(); row['turns'][0]['steps'][1]['stepId'] = row['turns'][0]['steps'][0]['stepId']
        self.assertIn('turn_1:missing_or_duplicate_committed_step_id', self.assess(row)[1])
        row = copy.deepcopy(self.base.row)
        row['turns'][0]['steps'][1]['result']['data']['storedQueryResult']['result']['status'] = 'no_data'
        self.assertEqual(self.assess(row)[3][0]['evidenceCoverage'], 'partial')
        row = self.diagnosis(); row['runState'] = 'setup_failed'
        self.assertEqual(self.evaluate([row])['caseResults'][0]['executionState'], 'failed')


    def test_queries_keep_the_target_and_only_allow_explicit_covered_subwindows(self):
        row = self.diagnosis()
        data = {'scope': {'resources': ['frozen-pod']}, 'storedQueryResult': {'queryResultId': 'q', 'facts': [], 'result': {
            'datasetId': 'metrics.pod-restarts', 'timeRange': self.window, 'rows': [], 'status': 'complete', 'exact': True}}}
        row['turns'][0]['steps'].append(self.step('execute_analysis_query', data))
        self.assertEqual(self.assess(row)[2], [])
        data['scope']['resources'] = ['another-pod']
        self.assertIn('turn_1:query_target_mismatch', self.assess(row)[2])
        data['scope']['resources'] = ['frozen-pod']
        subset = {**self.window, 'from': '2026-10-13T00:10:00Z'}
        data['storedQueryResult']['result']['timeRange'] = subset
        self.assertIn('turn_1:query_window_mismatch', self.assess(row)[2])
        data.update(coverageGap=True, requestedTimeRange=self.window)
        self.assertEqual(self.assess(row)[2], [])
        data['storedQueryResult']['result']['timeRange'] = {**self.window, 'to': '2026-10-13T00:40:00Z'}
        self.assertIn('turn_1:query_window_mismatch', self.assess(row)[2])


    def test_optional_query_and_clarification_reviews_can_also_fail_quality(self):
        query = copy.deepcopy(self.base.row)
        clarification = self.all_rows()[-1]
        for row in (query, clarification):
            review = self.review(self.diagnosis())
            review.update(caseId=row['caseId'], observationDigest='sha256:' + hashlib.sha256(json.dumps(row, sort_keys=True, ensure_ascii=False).encode()).hexdigest(),
                          evidenceStepIds=[query['turns'][0]['steps'][1]['stepId']] if row is query else [])
            self.assertEqual(self.evaluate([row], [review])['caseResults'][0]['reviewStatus'], 'PASSED')
            review['criteria']['factualAccuracy'] = False
            item = self.evaluate([row], [review])['caseResults'][0]
            self.assertEqual(item['state'], 'FAIL')
            self.assertEqual(item['reviewStatus'], 'FAILED')
        diagnostic = self.diagnosis(); review = self.review(diagnostic); review['evidenceStepIds'] = []
        with self.assertRaises(ValueError): self.evaluate([diagnostic], [review])

    def test_cli_cannot_overwrite_legacy_report_with_new_rubric(self):
        with tempfile.TemporaryDirectory() as directory:
            out = Path(directory) / 'report.json'; old = '{"schemaVersion":"assistant-evaluation-report/v1"}'; out.write_text(old)
            source = Path(directory) / 'observations.jsonl'; source.write_text(json.dumps(self.base.row) + '\n')
            result = subprocess.run([sys.executable, str(Path(__file__).with_name('evaluate.py')), '--suite', str(SUITE), '--observations', str(source), '--output', str(out)], capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(out.read_text(), old)


if __name__ == '__main__': unittest.main()
