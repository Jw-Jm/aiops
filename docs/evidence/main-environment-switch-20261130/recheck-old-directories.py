#!/usr/bin/env python3
"""New read-only observation with an explicit hostPath-to-mount proof."""
import datetime
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/main-environment-switch-20261130'
P = Path.home() / '.local/share/ops-platform/current-release-20261130'
ENV = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
K = ['kubectl', '--context', 'orbstack']
old = json.loads((E / 'main-before.json').read_text())
boot = json.loads((E / 'install-bootstrap.json').read_text())
paths = [v['spec']['local']['path'] for v in old['volumes']]
root = '/var/lib/rancher/k3s/storage'
assert len(paths) == 6 and all(str(Path(s).parent) == root for s in paths)
assert json.loads(subprocess.check_output(K + ['get', 'namespace', 'kube-system', '-o', 'json'], env=ENV))['metadata']['uid'] == old['clusterUID']
name = 'ops-oldpaths-readonly-verification'
manifest = dict(apiVersion='v1', kind='Pod', metadata=dict(name=name, namespace='ops-system', labels={'ops.platform.io/installation-id':boot['installationId'], 'ops.platform.io/test-owner':'main-environment-switch-20261130'}), spec=dict(nodeName='orbstack', restartPolicy='Never', activeDeadlineSeconds=60, automountServiceAccountToken=False, securityContext=dict(runAsUser=0, seccompProfile=dict(type='RuntimeDefault')), volumes=[dict(name='old-root', hostPath=dict(path=root, type='Directory'))], containers=[dict(name='verify', image='docker.io/library/postgres@sha256:75731e2765e7d0c8bb7dea960ef3bdcde68d16314991ab2057a2a74ea0fff257', imagePullPolicy='Never', command=['/bin/sh','-ec','test -d /storage; test -r /storage; test -x /storage; ls -A /storage >/dev/null; for name in "$@"; do test ! -e "/storage/$name" && test ! -L "/storage/$name" || exit 1; done; echo ALL_SIX_OLD_DIRECTORIES_ABSENT','verify', *[Path(s).name for s in paths]], volumeMounts=[dict(name='old-root', mountPath='/storage', readOnly=True)], securityContext=dict(allowPrivilegeEscalation=False, readOnlyRootFilesystem=True, capabilities=dict(drop=['ALL'])))]))
created = json.loads(subprocess.check_output(K + ['create', '-f', '-', '-o', 'json'], env=ENV, input=json.dumps(manifest).encode()))
uid = created['metadata']['uid']
report = dict(status='running', observation='new post-install read-only recheck; not a reconstruction of the earlier helper execution', capturedAt=datetime.datetime.now(datetime.timezone.utc).isoformat(), clusterUID=old['clusterUID'], podUID=uid, manifest=manifest, expectedHostPaths=paths)
try:
    deadline = time.monotonic() + 90
    while True:
        actual = json.loads(subprocess.check_output(K + ['-n','ops-system','get','pod',name,'-o','json'],env=ENV))
        assert actual['metadata']['uid'] == uid
        if actual['status']['phase'] in ('Succeeded','Failed'):
            break
        assert time.monotonic() < deadline, 'read-only helper timed out'
        time.sleep(2)
    output = subprocess.check_output(K + ['-n','ops-system','logs',name],env=ENV).decode().strip()
    exit_code = actual['status']['containerStatuses'][0]['state']['terminated']['exitCode']
    report.update(phase=actual['status']['phase'], exitCode=exit_code, output=output, observedVolumes=actual['spec']['volumes'], observedMounts=actual['spec']['containers'][0]['volumeMounts'])
    assert exit_code == 0 and output == 'ALL_SIX_OLD_DIRECTORIES_ABSENT'
    report.update(status='passed', allSixPreviousBackingPathsAbsent=True)
finally:
    with tempfile.NamedTemporaryFile(mode='w', suffix='.json') as file:
        json.dump(dict(apiVersion='v1',kind='DeleteOptions',preconditions=dict(uid=uid)),file);file.flush()
        subprocess.run(K + ['delete','--raw=/api/v1/namespaces/ops-system/pods/'+name,'-f',file.name],env=ENV,check=True,capture_output=True)
    subprocess.run(K + ['-n','ops-system','wait','--for=delete','pod/'+name,'--timeout=60s'],env=ENV,check=True,capture_output=True)
    report['helperDeletedWithUIDPrecondition'] = True
    (E/'old-directory-recheck.json').write_text(json.dumps(report,indent=2)+'\n')
print('Six exact former host directories absent; mount mapping and helper lifecycle retained')
