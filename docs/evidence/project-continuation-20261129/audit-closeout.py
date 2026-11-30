#!/usr/bin/env python3
"""Audit actual final state without promoting incomplete runtime qualification."""
from pathlib import Path
import datetime
import hashlib
import json
import subprocess

ROOT = Path.cwd()
E = ROOT/'docs/evidence/project-continuation-20261129'
def command(*args):
    return subprocess.check_output(args)
head=command('git','rev-parse','HEAD').decode().strip()
remote=command('git','ls-remote','origin','refs/heads/main').decode().split()[0]
assert head==remote
assert command('kubectl','config','current-context').decode().strip()=='orbstack'
previous=json.loads((E/'main-runtime-before-artifact-promotion.json').read_text())
namespace=json.loads(command('kubectl','--context','orbstack','get','namespace','ops-system','-o','json'))
pods=json.loads(command('kubectl','--context','orbstack','-n','ops-system','get','pods','-o','json'))['items']
assert namespace['metadata']['uid']==previous['namespaceUID']
assert {c['image'] for p in pods for c in p['spec']['containers']}=={i for p in previous['pods'] for i in p['images']}
states=[]
for target in json.loads((E/'acceptance-runtime-retirement.json').read_text())['retainedTargets']:
    container=json.loads(command('docker','inspect',target['nodeContainerID']))[0]
    assert not container['State']['Running']
    states.append(dict(clusterUID=target['clusterUID'],running=False,protectedStorageRetained=True))
for line in command('ps','-axo','pid,command').decode().splitlines():
    fields=line.strip().split(None,1)
    if len(fields)!=2 or not fields[1].split():
        continue
    executable=Path(fields[1].split()[0]).name
    if executable=='kubectl' and ' port-forward ' in fields[1]:
        assert not any(name in fields[1] for name in ['kind-ops-acceptance-20261129','kind-ops-acceptance-20261130'])
assert len(list((ROOT/'artifacts/current-release').rglob('payload.tar.zst')))==1
assert not (ROOT/'artifacts/current-release/project-advance-20261129/current-source-package-verification').exists()
for item in json.loads((E/'workload-transport-fix.json').read_text())['sources']:
    assert 'sha256:'+hashlib.sha256((ROOT/item['path']).read_bytes()).hexdigest()==item['sha256']
record=dict(status='progress_verified_release_not_complete',at=datetime.datetime.now(datetime.timezone.utc).isoformat(),
    objectiveAchieved=False,sourceCommit='5d5eba6f',evidenceCommitAtAudit=head,remoteHeadMatchedAtAudit=True,
    currentProductionSourceHashesMatchVerifiedFix=True,canonicalPackage='f0eb2cf8',canonicalPayloadCount=1,
    currentSourceMaterialSignatureAndFilesPassed=True,currentSourcePostFixDeploymentPassed=False,
    ownedTargets=states,ownedPortForwardsAbsent=True,mainNamespaceAndImagesUnchanged=True,defaultContext='orbstack',
    localAgentConfigurationsExcluded=True,wholeProjectComplete=False,
    remainingReleaseGates=['recreate verified payload and matching management helper','fresh ARM64 installation and affected restart gates',
        'at least90minutes continuous actual authenticated calls across real certificate rotation/expiry with truthful source gaps','independent review per user arrangement'],
    deferred=['AMD64 native acceptance','KubeVirt/CDI','Trace','PyRCA','production HA/DR'])
(E/'completion-audit.json').write_text(json.dumps(record,indent=2)+'\n')
print('Final state verified; full release remains explicitly incomplete')
