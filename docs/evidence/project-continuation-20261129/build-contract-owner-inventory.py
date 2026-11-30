#!/usr/bin/env python3
"""Crosscheck exact public operations and technical task ownership, not acceptance."""
import csv
import hashlib
import json
from pathlib import Path
import re
import yaml

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/project-continuation-20261129'
UI = ROOT / 'docs/plans/ui-v12-replication-20261021'
def csv_rows(name):
    return list(csv.DictReader((UI / name).open(encoding='utf-8-sig', newline='')))
contracts = csv_rows('contracts.csv')
audits = {r['contract_id']: r for r in csv_rows('evidence/contract-audit.csv')}
tasks = {r['task_id']: r for r in csv_rows('tasks.csv')}
progress = {r['task_id']: r for r in csv_rows('task-progress.csv')}
paths = yaml.safe_load((ROOT / 'api/openapi/platform-v1.yaml').read_text())['paths']
stream = json.loads((ROOT / 'docs/plans/project-ledger-scope.json').read_text())['workstreams']
overrides = {
    'C-037': ('sp05_handlers.go', 'ServeHTTP'),
    'C-039': ('sp05_handlers.go', 'ServeHTTP'),
    'C-050': ('model_connection_handlers.go', 'list'),
    'C-051': ('model_connection_handlers.go', 'create'),
    'C-052': ('model_connection_handlers.go', 'update'),
    'C-053': ('model_connection_handlers.go', 'test'),
    'C-054': ('model_connection_handlers.go', 'getTest'),
    'C-058': ('action_handlers.go', 'ServeHTTP'),
    'C-136': ('investigation_capabilities.go', 'ServeCapabilities'),
    'C-170': ('native_users.go', 'ServeHTTP'),
    'C-171': ('native_users.go', 'listMappings'),
    'C-178': ('metrics_handlers.go', 'serveMetrics'),
    'C-179': ('metrics_handlers.go', 'serveMetrics'),
}
rows = []
for contract in contracts:
    cid, method, path = (contract[key] for key in ('contract_id', 'method', 'path'))
    operation = paths.get(path, {}).get(method.lower())
    refs = []
    if operation is not None:
        if cid in overrides:
            name, symbol = overrides[cid]
            refs.append(('internal/httpapi/' + name, symbol))
        else:
            text = audits[cid]['handler']
            refs = [(file, symbol) for file, symbol in re.findall(r'(internal/[A-Za-z0-9_./-]+\.go):(?:[A-Za-z0-9_]+\.)?([A-Za-z0-9_]+)', text) if symbol != 'dispatch']
            if cid == 'C-075':
                refs = [('internal/httpapi/assistant_handlers.go', 'ServeHTTP')]
        assert refs, 'declared operation without reviewed reference: ' + cid
    references = []
    for file, symbol in refs:
        source = (ROOT / file).read_text()
        pattern = re.compile(r'^func (?:\([^\n]*\) )?' + re.escape(symbol) + r'\(', re.M)
        matches = list(pattern.finditer(source))
        assert matches, (cid, file, symbol, len(matches))
        if cid == 'C-136':
            matches = [match for match in matches if source[match.start():source.index('\n', match.start())].startswith('func (h *SP04Handlers)')]
        assert len(matches) == 1, (cid, file, symbol, len(matches))
        references.append(dict(path=file, symbol=symbol, line=source.count('\n', 0, matches[0].start()) + 1, sha256='sha256:' + hashlib.sha256(source.encode()).hexdigest()))
    task = contract['primary_task']
    assert task in tasks and task in progress
    rows.append(dict(contractId=cid, method=method, path=path, technicalOwnerTask=task,
                     ownerMeaning='existing implementation task, not a named person or CODEOWNER',
                     workstreamIds=[w['id'] for w in stream if task in w['tasks']],
                     publicOperationDeclared=operation is not None,
                     operationId=operation.get('operationId') if operation else None,
                     implementationReferences=references,
                     assessment='source_reference_present_not_runtime_acceptance' if operation else 'exact_public_operation_missing',
                     historicalAuditReference='docs/plans/ui-v12-replication-20261021/evidence/contract-audit.csv#'+cid,
                     productAcceptance='not_established_by_this_inventory'))
assert len(rows) == len({r['contractId'] for r in rows}) == len(contracts)
assert all(r['workstreamIds'] for r in rows)
result = dict(schemaVersion='contract-owner-inventory/v1', asOf='2026-11-30',
              scope='exact 179-operation UI contract inventory; public-contract declaration and validated source symbols; no behavioral or product acceptance promotion',
              counts=dict(operations=len(rows), ownedTechnicalTasks=len({r['technicalOwnerTask'] for r in rows}),
                          exactPublicDeclarations=sum(r['publicOperationDeclared'] for r in rows),
                          missingExactPublicOperations=sum(not r['publicOperationDeclared'] for r in rows)),
              caveats=['Legacy step-up and ingestion endpoints can have explicit runtime restrictions despite source references.',
                       'Case-draft knowledge APIs do not establish the full knowledge import/publish/index/search product.',
                       'Alternative claim/follow-ups paths do not satisfy missing assignments/follow-up-tasks contracts.',
                       'Technical ownership records an existing task, not a new staff assignment.'], operations=rows)
(ROOT / 'docs/plans/contract-owners.json').write_text(json.dumps(result, indent=2, ensure_ascii=False) + '\n')
(E / 'contract-owner-crosscheck.json').write_text(json.dumps(dict(status='passed', counts=result['counts'],
    sourceSymbolsValidated=True, uniqueOwnersForAllContractIds=True, runtimeReexecuted=False), indent=2) + '\n')
print(result['counts'])
