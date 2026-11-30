import copy
import importlib.util
from pathlib import Path
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('project_ledger', Path(__file__).with_name('build-project-ledger.py'))
ledger = importlib.util.module_from_spec(spec)
spec.loader.exec_module(ledger)


class ContractOwnerIntegrity(unittest.TestCase):
    def build_with(self, owners):
        contracts = ledger.indexed(ledger.read_csv('contracts.csv'), 'contract_id')
        ledger.attach_contract_owners(contracts, owners, 'docs/plans/contract-owners.json')
        return contracts

    def test_missing_duplicate_or_misbound_owner_is_rejected(self):
        original = ledger.read_json('docs/plans/contract-owners.json')
        for kind in ['missing', 'duplicate', 'method', 'path', 'task', 'reference']:
            with self.subTest(kind=kind):
                owners = copy.deepcopy(original)
                row = owners['operations'][0]
                if kind == 'missing':
                    owners['operations'].pop()
                elif kind == 'duplicate':
                    owners['operations'].append(copy.deepcopy(row))
                elif kind == 'method':
                    row['method'] = 'DELETE'
                elif kind == 'path':
                    row['path'] += ':different'
                elif kind == 'task':
                    row['technicalOwnerTask'] = 'P0-01'
                else:
                    row['implementationReferences'][0]['path'] = 'internal/httpapi/absent-owner-reference.go'
                with self.assertRaises(ValueError):
                    self.build_with(owners)

    def test_changed_source_is_visible_without_promoting_snapshot_acceptance(self):
        owners = ledger.read_json('docs/plans/contract-owners.json')
        owners['operations'][0]['implementationReferences'][0]['sha256'] = 'sha256:' + '0' * 64
        result = self.build_with(owners)
        row = result['C-001']
        self.assertFalse(row['implementationReferenceSnapshot'][0]['currentSourceMatchesSnapshot'])
        self.assertEqual(row['ownerSnapshotAsOf'], owners['asOf'])
        self.assertEqual(row['ownerInventoryMeaning'], 'technical_task_ownership_and_dated_source_snapshot_not_product_acceptance')


class CurrentDeliveryEvidence(unittest.TestCase):
    def test_pending_or_mismatched_delivery_is_never_promoted(self):
        readiness = dict(status='passed_bounded_arm64_development_delivery', payloadDigest='sha256:current',
                         productionQualified=False, mainRuntimeReplaced=False)
        promotion = dict(status='passed', currentPayloadDigest='sha256:current', installablePayloadCount=1,
                         productionQualified=False, mainRuntimeReplaced=False)
        scope = {'currentDevelopmentDelivery': {'readiness': 'ready.json', 'promotion': 'promoted.json'}}
        for field, value, target in [('status', 'running', 0), ('status', 'pending', 1),
                                     ('currentPayloadDigest', 'sha256:previous', 1),
                                     ('installablePayloadCount', 2, 1), ('productionQualified', True, 0),
                                     ('mainRuntimeReplaced', True, 1)]:
            with self.subTest(field=field, value=value, target=target):
                reports = copy.deepcopy([readiness, promotion])
                reports[target][field] = value
                with patch.object(ledger, 'read_json', side_effect=reports):
                    with self.assertRaises(ValueError):
                        ledger.current_delivery(scope)
        with patch.object(ledger, 'read_json', side_effect=[readiness, promotion]):
            result = ledger.current_delivery(scope)
        self.assertIn('not_whole_product_or_historical40_reacceptance', result['meaning'])
        self.assertEqual(result['readiness']['payloadDigest'], 'sha256:current')
        with patch.object(ledger, 'read_json') as read:
            self.assertIsNone(ledger.current_delivery({}))
            read.assert_not_called()


if __name__ == '__main__':
    unittest.main()
