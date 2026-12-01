#!/usr/bin/env python3
"""Compare this batch's actual private database values with changed public files."""
import base64
import json
from pathlib import Path
import subprocess

ROOT=Path.cwd()
E=ROOT/'docs/evidence/resource-service-closure-20261201'
P=Path.home()/'.local/share/ops-platform/resource-service-batch-20261201'
values=set()
for name in ['postgres-password','postgres-test-url']:
    raw=(P/name).read_bytes().strip()
    assert len(raw)>=32
    values.update([raw,base64.b64encode(raw),json.dumps(raw.decode())[1:-1].encode()])
names=subprocess.check_output(['git','diff','HEAD','--name-only','-z']).decode().split('\0')
names+=subprocess.check_output(['git','ls-files','--others','--exclude-standard','-z']).decode().split('\0')
names+=[str(p.relative_to(ROOT)) for p in E.rglob('*') if p.is_file()]
names=sorted({name for name in names if name and not name.startswith(('.codex/','.claude/')) and name!='CLAUDE.md' and '__pycache__' not in name and (ROOT/name).is_file()})
matched=[name for name in names if any(value in (ROOT/name).read_bytes() for value in values)]
report=dict(status='failed' if matched else 'passed',scope='exact actual batch PostgreSQL password/URL representations versus changed public files; not a generic repository security audit',publicFilesChecked=len(names),privateRepresentationsCompared=len(values),matchedPaths=matched,privateValuesPrinted=False)
(E/'private-boundary.json').write_text(json.dumps(report,indent=2)+'\n')
assert not matched,'private database value matched public paths: '+','.join(matched)
print('Actual batch database credentials absent from public changes:',len(names),'files')
