#!/usr/bin/env python3
"""Prepare faults only in the separately owned kind cluster; no user context change."""
import argparse,json,os,subprocess,time
from pathlib import Path
p=argparse.ArgumentParser();p.add_argument('--output',type=Path,required=True);args=p.parse_args()
owner=json.loads(Path('/tmp/ops-quality-live-owner.json').read_text())
assert owner['name'].startswith('ops-evidence-')
assert Path(os.environ['KUBECONFIG']).resolve()==Path(owner['directory'],'kubeconfig').resolve()
def kube(*argv,body=None):
 return subprocess.check_output(['kubectl','--request-timeout=10s',*argv],input=json.dumps(body).encode() if body is not None else None,stderr=subprocess.PIPE)
worker=owner['name']+'-worker'
inspect=json.loads(subprocess.check_output(['docker','inspect',worker]))[0]
assert inspect['Config']['Labels'].get('io.x-k8s.kind.cluster')==owner['name']
existing=args.output/'live-source/receipt.json'
if existing.exists() and json.loads(existing.read_text()).get('finishedAt'):
 import hashlib
 saved=json.loads((args.output/'actual-fault-setup.json').read_text())
 config=json.loads((args.output/'live-source/config.json').read_text())
 assert config['clusterUid']==json.loads(kube('get','namespace','kube-system','-o','json'))['metadata']['uid']
 actual=json.loads(kube('get','pods','-n',config['namespace'],'-o','json'))['items']
 assert {p['metadata']['name']:p['metadata']['uid'] for p in actual}=={p['metadata']['name']:p['metadata']['uid'] for p in saved['pods']}
 assert saved['nodeUID']==json.loads(kube('get','node',worker,'-o','json'))['metadata']['uid']
 proof=json.loads(existing.read_text());assert not proof['errors']
 assert proof['observationsDigest']=='sha256:'+hashlib.sha256((args.output/'live-source/observations.jsonl').read_bytes()).hexdigest()
 if not inspect['State']['Paused']:subprocess.run(['docker','pause',worker],check=True,stdout=subprocess.DEVNULL)
 for _ in range(120):
  node=json.loads(kube('get','node',worker,'-o','json'))
  ready=next(c for c in node['status']['conditions'] if c['type']=='Ready')
  if ready['status']!='True':break
  time.sleep(1)
 else:raise RuntimeError('owned current node did not become NotReady')
 (args.output/'replayed-source.json').write_text(json.dumps({'replayedActualCollection':True,'sourceReceiptDigest':hashlib.sha256(existing.read_bytes()).hexdigest(),'currentNodeCondition':ready},indent=2)+'\n')
 print('Reusing immutable actual collection; current object UIDs and fault rechecked')
 raise SystemExit(0)
image='rancher/mirrored-library-busybox:1.37.0'
archive=Path(owner['directory'])/'busybox-arm64.tar'
try:
 subprocess.run(['docker','image','save','--platform','linux/arm64','-o',str(archive),image],check=True)
 subprocess.run(['kind','load','image-archive',str(archive),'--name',owner['name']],check=True)
finally:
 archive.unlink(missing_ok=True)
ns='ops-assistant-live-20261127'
label={'ops.platform.test':'ops-quality-20261127','ops.task':'assistant-live-20261013'}
namespace={'apiVersion':'v1','kind':'Namespace','metadata':{'name':ns,'labels':label}}
kube('create','-f','-',body=namespace)
commands={'fault-pod':'''echo '{"level":"error","event":"owned_test_exit","exitCode":17}'; sleep 4; exit 17''','sample-pod':'''while true; do echo '{"level":"info","event":"owned_test_heartbeat"}'; sleep 5; done'''}
for name,command in commands.items():
 pod={'apiVersion':'v1','kind':'Pod','metadata':{'name':name,'namespace':ns,'labels':label},'spec':{'nodeName':owner['name']+'-control-plane','tolerations':[{'operator':'Exists'}],'containers':[{'name':'app','image':image,'imagePullPolicy':'Never','command':['sh','-c',command],'resources':{'requests':{'cpu':'10m','memory':'8Mi'},'limits':{'cpu':'100m','memory':'32Mi'}}}]}}
 kube('create','-f','-',body=pod)
for _ in range(120):
 pods=json.loads(kube('get','pods','-n',ns,'-o','json'))['items']
 states={o['metadata']['name']:(o.get('status',{}).get('containerStatuses') or [{}])[0] for o in pods}
 if states.get('fault-pod',{}).get('restartCount',0)>=1 and states.get('sample-pod',{}).get('state',{}).get('running'):break
 time.sleep(1)
else:raise RuntimeError('actual fault and sample containers did not start')
before=json.loads(kube('get','node',worker,'-o','json'))
ready=lambda n:next(c for c in n['status']['conditions'] if c['type']=='Ready')
assert ready(before)['status']=='True'
subprocess.run(['docker','pause',worker],check=True,stdout=subprocess.DEVNULL)
for _ in range(120):
 after=json.loads(kube('get','node',worker,'-o','json'))
 if ready(after)['status']!='True':break
 time.sleep(1)
else:raise RuntimeError('owned worker did not become NotReady')
receipt={'fixtureOnly':False,'isolatedKindCluster':owner['name'],'nodeImage':inspect['Image'],'pausedWorker':worker,'nodeUID':after['metadata']['uid'],'nodeBefore':ready(before),'nodeAfter':ready(after),'pods':pods,'testFault':'known process exit 17; owned worker container paused; no production fault cause claim'}
args.output.mkdir(parents=True,exist_ok=True)
(args.output/'actual-fault-setup.json').write_text(json.dumps(receipt,indent=2)+'\n')
print('Actual owned Pod restart and Node NotReady observed')
