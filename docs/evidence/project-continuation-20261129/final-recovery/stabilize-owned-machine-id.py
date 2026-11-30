#!/usr/bin/env python3
"""Keep one owned ARM64 kind node's simulated hardware identity across restarts."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import time
import uuid

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/project-continuation-20261129/final-recovery'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
owner = json.loads((P / 'owner.json').read_text())
node = owner['nodeContainerID']
assert json.loads(subprocess.check_output(['docker','inspect',node]))[0]['Config']['Labels']['io.x-k8s.kind.cluster'] == owner['name']
ENV = {**os.environ, 'KUBECONFIG': str(P/'kubeconfig')}
K = ['kubectl','--context','kind-'+owner['name']]
def native_node():
    value = json.loads(subprocess.check_output(K+['get','node',owner['name']+'-control-plane','-o','json'],env=ENV))
    assert value['metadata']['uid'] == owner['nodeUID'] and value['status']['nodeInfo']['architecture'] == 'arm64'
    return value
current = native_node()
before = current['status']['nodeInfo']['systemUUID']
machine = subprocess.check_output(['docker','exec',node,'cat','/etc/machine-id']).decode().strip()
assert before == machine, 'this prerequisite fix only applies to the observed ARM64 machine-id fallback'
expected = before
restoring_known_identity = (E/'cluster-registration.json').exists()
if restoring_known_identity:
    tenant = str(uuid.UUID(json.loads((E/'isolated-install-inputs.json').read_text())['tenantId']))
    assert str(uuid.UUID(owner['nodeUID'])) == owner['nodeUID']
    sql = "SELECT metadata->'sourceValues'->>'uuid' FROM platform.resource_entities WHERE tenant_id='"+tenant+"' AND kind='Node' AND canonical_id LIKE '%/Node/"+owner['nodeUID']+"' AND deleted_at IS NULL"
    values = subprocess.check_output(K+['-n','ops-system','exec','ops-postgresql-0','--','psql','-U','ops_bootstrap','-d','ops','-At','-c',sql],env=ENV).decode().splitlines()
    assert len(values) == 1
    expected = values[0]
assert re.fullmatch('[0-9a-f]{32}', expected)
original = subprocess.check_output(['docker','exec',node,'cat','/usr/local/bin/entrypoint'])
marker = b'fix_machine_id() {\n'
assert original.count(marker) == 1
patched = original
if b'/kind/ops-stable-machine-id' not in original:
    prefix = b'''  # Owned acceptance prerequisite: a restart keeps this node's original identity.
  if [[ -f /kind/ops-stable-machine-id ]]; then
    cp /kind/ops-stable-machine-id /etc/machine-id
    return
  fi
'''
    patched = original.replace(marker, marker+prefix)
    subprocess.run(['docker','exec',node,'cp','/usr/local/bin/entrypoint','/kind/ops-original-entrypoint'],check=True)
    subprocess.run(['docker','exec','-i',node,'sh','-ec','cat > /usr/local/bin/entrypoint; chmod 0755 /usr/local/bin/entrypoint'],input=patched,check=True)
subprocess.run(['docker','exec','-i',node,'sh','-ec','umask 077; cat > /kind/ops-stable-machine-id; cp /kind/ops-stable-machine-id /etc/machine-id'],input=(expected+'\n').encode(),check=True)
subprocess.run(['docker','exec',node,'systemctl','restart','kubelet'],check=True)
for _ in range(60):
    if native_node()['status']['nodeInfo']['systemUUID'] == expected:
        break
    time.sleep(1)
else:
    raise AssertionError('owned node did not restore its original simulated hardware identity')
record = dict(status='passed', clusterUID=owner['clusterUID'], nodeUID=owner['nodeUID'],
              observedChangedSystemUUID=before, expectedSystemUUID=expected, restoredKnownInitialIdentity=restoring_known_identity,
              entrypointBeforeSHA256='sha256:'+hashlib.sha256(original).hexdigest(), entrypointAfterSHA256='sha256:'+hashlib.sha256(patched).hexdigest(),
              kindImageUnmodified=True, ownedContainerWritableInfrastructureAdjusted=True, databaseOrPlatformIdentityRulesModified=False,
              reason='stock kind entrypoint regenerates machine-id each restart; this ARM64 guest lacks DMI and kubelet uses machine-id as systemUUID',
              scope='owned test infrastructure prerequisite only; hardware-change rejection is retained and the original failed restart remains evidence')
(E/'stable-machine-id-prerequisite.json').write_text(json.dumps(record,indent=2)+'\n')
print('Owned kind hardware identity pinned to its original value; platform guards and database history unchanged')
