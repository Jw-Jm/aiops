#!/usr/bin/env python3
"""Promote only a fully evidenced local ARM64 package; do not touch any cluster."""
import datetime
import hashlib
import json
from pathlib import Path
import shutil
import subprocess

ROOT = Path.cwd()
RELEASE = ROOT / 'artifacts/current-release'
BASE = RELEASE / 'project-advance-20261129'
E = ROOT / 'docs/evidence/project-continuation-20261129'
ready = json.loads((E/'final-release-readiness.json').read_text())
assert ready['status'] == 'passed_bounded_arm64_development_delivery'
assert ready['mainRuntimeReplaced'] is False and ready['productionQualified'] is False
new = BASE/'bundle'
current = RELEASE/'arm64'
retired = RELEASE/'retired-during-project-promotion'
assert not retired.exists()
manifest = json.loads((new/'bundle.lock.json').read_text())
old = json.loads((current/'bundle.lock.json').read_text())
assert ready['payloadDigest'] == manifest['payload']['digest']
assert old['payload']['digest'] == 'sha256:f0eb2cf8d3e60688fde56fedd67e55e15dd9588e52a898445d9da6e50ac04dbb'
metadata = E/'previous-current-package-metadata'
metadata.mkdir(exist_ok=False)
for name in ['bundle.lock.json','bundle.lock.sig','payload.sha256','source-binding.json']:
    if (current/name).is_file():
        shutil.copy2(current/name,metadata/name)
trust = Path.home()/'.local/share/ops-platform/task-2.7-core/bundle-trust-public.pem'
current.rename(retired)
new.rename(current)
try:
    result = subprocess.run([str(BASE/'opsctl-host'),'bundle','verify','--manifest',str(current/'bundle.lock.json'),
        '--signature',str(current/'bundle.lock.sig'),'--payload',str(current/'payload.tar.zst'),'--key',str(trust)],capture_output=True,check=True)
    verified = json.loads(result.stdout)
    assert verified['signatureVerified'] and verified['payloadDigest'] == ready['payloadDigest'] and verified['payloadFilesVerified'] == 102
except BaseException:
    current.rename(new)
    retired.rename(current)
    raise
for name in ['opsctl','management-tool.json','management-tool.sig']:
    temporary = RELEASE/'tools'/('.project-current-'+name)
    shutil.copy2(BASE/'management-tool'/name,temporary)
    temporary.replace(RELEASE/'tools'/name)
shutil.copy2(BASE/'materials/build-spec.json', RELEASE/'final-inputs/build-spec.json')
shutil.rmtree(retired)
installable = list(RELEASE.rglob('payload.tar.zst'))
assert installable == [current/'payload.tar.zst'], [str(path.relative_to(RELEASE)) for path in installable]
(E/'promoted-package-verification.json').write_text(json.dumps(verified,indent=2)+'\n')
(E/'package-promotion.json').write_text(json.dumps(dict(status='passed',at=datetime.datetime.now(datetime.timezone.utc).isoformat(),
    previousPayloadDigest=old['payload']['digest'],currentPayloadDigest=ready['payloadDigest'],
    canonicalPath='artifacts/current-release/arm64',installablePayloadCount=1,
    retiredPayloadRemoved=True,historicalMetadataRetained=True,managementHelperSigned=True,
    clusterWrites=0,mainRuntimeReplaced=False,productionQualified=False,
    scope='local current development artifact only; whole product and original40-case acceptance not promoted'),indent=2)+'\n')
print('Single local ARM64 package promoted; old installer payload retired; no cluster or main runtime changes')
