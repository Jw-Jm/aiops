#!/usr/bin/env python3
"""Retire the failed installer payload, preserving signed metadata and current build inputs."""
import datetime
import hashlib
import json
from pathlib import Path
import shutil

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/project-continuation-20261129'
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
RELEASE = ROOT / 'artifacts/current-release'
old_digest = 'sha256:f0eb2cf8d3e60688fde56fedd67e55e15dd9588e52a898445d9da6e50ac04dbb'
candidate_digest = 'sha256:80b7003384ac8cb9dda1746b2bc105544ed3e18ffbd1520d3032c6c02b78c5c4'
def load(path):
    return json.loads(path.read_text())
def sha(path):
    return 'sha256:' + hashlib.sha256(path.read_bytes()).hexdigest()
assert load(E/'final-recovery/steady-runtime-observation.json')['status'] == 'failed'
assert load(E/'strict-v1-readiness-refusal.json')['status'] == 'refused_as_expected'
assert load(E/'bounded-runtime-qualification-refusal.json')['status'] == 'refused_as_expected'
assert load(RELEASE/'arm64/bundle.lock.json')['payload']['digest'] == old_digest
assert load(BASE/'bundle/bundle.lock.json')['payload']['digest'] == candidate_digest
archive = E/'candidate-attempt-05-lifetime-failure'
archive.mkdir(exist_ok=False)
for name in ['bundle.lock.json','bundle.lock.sig','payload.sha256','source-binding.json']:
    shutil.copy2(BASE/'bundle'/name, archive/name)
for name in ['source-binding-verification.json','release-material-source-map.json','candidate-native-bundle-verification.json','management-tool-verification.json']:
    shutil.copy2(E/name, archive/name)
for name in ['management-tool.json','management-tool.sig']:
    shutil.copy2(BASE/'management-tool'/name, archive/name)
lock = load(BASE/'runtime-final-arm64/platform-source.lock.json')
differences = [dict(path=row['path'], packagedSHA256=row['digest'], currentSHA256=sha(ROOT/row['path']))
               for row in lock['firstPartyFiles'] if sha(ROOT/row['path']) != row['digest']]
assert {row['path'] for row in differences} == {'internal/app/sp04_runtime.go','internal/app/sp06_runtime.go','internal/app/command_runner.go'}
new_source = 'internal/app/workload_transport.go'
assert new_source not in {row['path'] for row in lock['firstPartyFiles']}
assert load(E/'workload-transport-linux-arm64-regression.json')['status'] == 'passed'
shutil.rmtree(BASE/'bundle')
payloads = list(RELEASE.rglob('payload.tar.zst'))
assert payloads == [RELEASE/'arm64/payload.tar.zst']
inputs = load(BASE/'materials/build-spec.json')['files']
assert len(inputs) == 102 and all(Path(row['source']).is_file() for row in inputs)
record = dict(status='failed_candidate_payload_retired', at=datetime.datetime.now(datetime.timezone.utc).isoformat(),
    retiredPayloadDigest=candidate_digest, canonicalPayloadDigest=old_digest, installablePayloadCount=1,
    signedMetadataRetained=str(archive.relative_to(ROOT)), currentBuildInputFilesRetained=len(inputs),
    protectedStorageRemoved=False, mainRuntimeReplaced=False, currentCodeFixPackaged=False,
    reason='persistent403 lifetime gate failed; pool-rotation source fix passed hostrace/LinuxARM64 regressions but is not yet rebuilt or deployed')
(E/'failed-candidate-retirement.json').write_text(json.dumps(record,indent=2)+'\n')
(E/'source-binding-verification.json').write_text(json.dumps(dict(status='not_current_runtime_source',payloadDigest=candidate_digest,
    runtimeSourceFilesMatchCurrentRoot=False, priorVerifiedReport=str((archive/'source-binding-verification.json').relative_to(ROOT)),
    modifiedPackagedSourceFiles=differences, newUnreleasedProductionSource=dict(path=new_source,sha256=sha(ROOT/new_source)),
    canonicalPackageUnchanged=True, scope='candidate source proof retained historically; new TLS transport fix is unshipped'),indent=2)+'\n')
(E/'final-release-readiness.json').write_text(json.dumps(dict(status='held_lifetime_gate_failed_unreleased_source_fix',
    payloadDigest=candidate_digest,canonicalPayloadDigest=old_digest,clusterUID='7d3082a2-6333-46de-916c-2cba2c8c1495',
    mainRuntimeReplaced=False,productionQualified=False,currentCodeFixPackaged=False,
    remaining=['rebuild signed current-source ARM64 material','fresh install and affected restart gates','continuous authenticated calls across real OpenBao leaf expiry/rotation','independent final review as arranged by user'],
    strictGate='failed',boundedRecoveryGate='refused_sustained403',candidatePayloadRetired=True),indent=2)+'\n')
print('Failed candidate retired; exactly one canonical installer payload retained; new fix remains unshipped')
