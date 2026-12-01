#!/usr/bin/env python3
"""Create only this batch's isolated database; never use the main database."""
import datetime
import json
import os
from pathlib import Path
import secrets
import subprocess
import time

os.umask(0o077)
ROOT = Path.cwd()
E = ROOT / 'docs/evidence/resource-service-closure-20261201'
P = Path.home() / '.local/share/ops-platform/resource-service-batch-20261201'
OWNER = 'resource-service-batch-20261201'
NAME = 'ops-resource-service-pg-20261201'
IMAGE = 'docker.io/library/postgres@sha256:75731e2765e7d0c8bb7dea960ef3bdcde68d16314991ab2057a2a74ea0fff257'
D = ['docker', '--context', 'orbstack']
P.mkdir(mode=0o700,parents=True,exist_ok=True)

def call(*args):
    return subprocess.check_output(D+list(args),stderr=subprocess.DEVNULL).decode().strip()

owner_file = P/'postgres-owner.json'
if owner_file.exists():
    owner = json.loads(owner_file.read_text())
    assert owner['owner']==OWNER
else:
    # A pre-existing external object is never adopted by name.
    assert not call('ps','-aq','--filter','name=^/'+NAME+'$')
    assert not call('network','ls','-q','--filter','name=^'+NAME+'$')
    owner = dict(owner=OWNER,name=NAME,image=IMAGE)
    owner_file.write_text(json.dumps(owner,indent=2)+'\n')

if not owner.get('networkID'):
    owner['networkID'] = call('network','create','--label','ops.platform.io/test-owner='+OWNER,NAME)
    owner_file.write_text(json.dumps(owner,indent=2)+'\n')
network = json.loads(call('network','inspect',owner['networkID']))[0]
assert network['Labels']['ops.platform.io/test-owner']==OWNER
if not owner.get('containerID'):
    password_file = P/'postgres-password'
    if not password_file.exists():password_file.write_text(secrets.token_hex(32))
    env = P/'postgres.env'
    env.write_text('POSTGRES_PASSWORD='+password_file.read_text()+'\n')
    try:
        owner['containerID'] = call('run','-d','--name',NAME,'--restart=no','--pull=never','--platform=linux/arm64',
            '--network',owner['networkID'],'--label','ops.platform.io/test-owner='+OWNER,'--env-file',str(env),
            '--publish','127.0.0.1::5432','--memory=1g','--cpus=2',IMAGE)
        owner_file.write_text(json.dumps(owner,indent=2)+'\n')
    finally:env.unlink()
container = json.loads(call('inspect',owner['containerID']))[0]
assert container['Config']['Labels']['ops.platform.io/test-owner']==OWNER
assert container['State']['Running'], 'owned database is stopped; inspect its state before any restart'
port = container['NetworkSettings']['Ports']['5432/tcp'][0]
assert port['HostIp']=='127.0.0.1'
deadline=time.monotonic()+45
while subprocess.run(D+['exec',owner['containerID'],'pg_isready','-U','postgres'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL).returncode:
    assert time.monotonic()<deadline,'owned PostgreSQL did not become ready'
    time.sleep(1)
dsn='postgresql://postgres:'+(P/'postgres-password').read_text()+'@127.0.0.1:'+port['HostPort']+'/postgres?sslmode=disable'
(P/'postgres-test-url').write_text(dsn)
volumes=[m['Name'] for m in container['Mounts'] if m['Type']=='volume']
owner.update(volumes=volumes,hostPort=port['HostPort'])
owner_file.write_text(json.dumps(owner,indent=2)+'\n')
report=dict(status='passed',capturedAt=datetime.datetime.now(datetime.timezone.utc).isoformat(),owner=OWNER,
    containerID=owner['containerID'],networkID=owner['networkID'],internalNetwork=network['Internal'],loopbackOnly=True,
    image=IMAGE,restartPolicy=container['HostConfig']['RestartPolicy']['Name'],volumes=volumes,
    mainDatabaseUsed=False,mainKubernetesResourcesModified=False,credentialsOutsideRepository=True,
    cleanup='Do not remove this owned volume while evidence/audit protection requires retention; stop the container when testing ends.')
(E/'owned-postgres.json').write_text(json.dumps(report,indent=2)+'\n')
print('Task-owned PostgreSQL ready on a dedicated network and loopback port; private URL stored outside Git')
