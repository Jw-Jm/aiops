#!/usr/bin/env python3
"""Bind the candidate to its actual frozen inputs, independently of Git baseline."""
import hashlib
import json
from pathlib import Path
import subprocess
import tarfile

ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
E = ROOT / 'docs/evidence/project-continuation-20261129'
FROZEN = BASE / 'build-source-final'
def digest(raw):
    return 'sha256:' + hashlib.sha256(raw).hexdigest()
files = {str(p.relative_to(FROZEN)): digest(p.read_bytes()) for p in sorted(FROZEN.rglob('*')) if p.is_file()}
assert len(files) == json.loads((E / 'final-runtime-freeze-v5.json').read_text())['files']
assert digest(json.dumps(files, sort_keys=True, separators=(',', ':')).encode()) == json.loads((E / 'final-runtime-freeze-v5.json').read_text())['manifestSHA256']
drift = [name for name, expected in files.items() if not (ROOT / name).is_file() or digest((ROOT / name).read_bytes()) != expected]
runtime = json.loads((BASE / 'runtime-final-arm64/offline-rebuild.json').read_text())
lock = json.loads((BASE / 'bundle/bundle.lock.json').read_text())
source_lock = json.loads((BASE / 'runtime-final-arm64/platform-source.lock.json').read_text())
first_party = {row['path']: row['digest'] for row in source_lock['firstPartyFiles']}
assert len(first_party) == runtime['firstPartyFileCount']
allowed_post_build = {'scripts/build-project-ledger.py'}
assert set(drift) <= allowed_post_build and not set(drift).intersection(first_party), drift
post_build = {name: dict(frozenSHA256=files[name], currentSHA256=digest((ROOT / name).read_bytes()),
                        reason='non-shipped ledger reporting maintenance after runtime freeze',
                        includedInFrozenBuildSnapshot=True, includedInSignedRuntimeSource=False)
              for name in drift}
for name in ['Makefile', 'test/e2e/openbao_bootstrap_test.go']:
    assert name not in files and name not in first_party
    baseline = subprocess.check_output(['git', 'show', '744faf6c4a7c5aa28fc5337c13447e5c6652d95d:' + name])
    post_build[name] = dict(baselineSHA256=digest(baseline), currentSHA256=digest((ROOT / name).read_bytes()),
                           reason='repository-only developer-check/legacy-fixture maintenance after build',
                           includedInFrozenBuildSnapshot=False, includedInSignedRuntimeSource=False)
source_archive = BASE / 'runtime-final-arm64/platform-source.tar'
assert digest(source_archive.read_bytes()) == runtime['platformSourceBundleSHA256']
with tarfile.open(source_archive) as archive:
    members = {member.name: member for member in archive if member.isfile()}
    for name, expected in first_party.items():
        assert files[name] == expected
        assert digest(archive.extractfile(members[name]).read()) == expected, name
    archive_files = len(members)
assert archive_files >= len(first_party)
binding = dict(schemaVersion='release-source-binding/v1', sourceCommit='744faf6c4a7c5aa28fc5337c13447e5c6652d95d',
               uncommittedDevelopmentBuild=True, sourceCommitMeaning='baseline only; sourceFiles bind the actual uncommitted build inputs',
               target='linux/arm64 CGO_ENABLED=0', buildHost='Darwin ARM64', buildSpecBundleID=lock['bundleId'],
               payloadDigest=lock['payload']['digest'], runtimeSourceDigest=runtime['runtimeSourceBundleSHA256'],
               platformSourceDigest=runtime['platformSourceBundleSHA256'], sourceFiles=files,
               runtimeBinaries=runtime['binaries'], network='OS network deny, Go proxy/sumdb/VCS off; Docker network none and no pull',
               acceptanceEvidence='docs/evidence/project-continuation-20261129/README.md', postBuildNonRuntimeRepositoryUpdates=post_build)
(BASE / 'bundle/source-binding.json').write_text(json.dumps(binding, indent=2) + '\n')
(E / 'source-binding-verification.json').write_text(json.dumps(dict(status='passed', frozenFiles=len(files), archivedSourceFiles=archive_files,
    currentRootMatchesFrozenInputs=not drift, runtimeSourceFilesMatchCurrentRoot=True,
    postBuildNonRuntimeRepositoryUpdates=post_build, payloadDigest=lock['payload']['digest'], platformSourceDigest=runtime['platformSourceBundleSHA256'],
    sourceBindingSHA256=digest((BASE / 'bundle/source-binding.json').read_bytes()), bindingInsideSignedPayload=False,
    scope='unsigned sidecar records build-input identity; shipped runtime source and payload integrity are independently checked against signed material'), indent=2) + '\n')
print('Shipped runtime source matches current root:', len(first_party), '; explicit non-runtime reporting updates:', len(post_build))
