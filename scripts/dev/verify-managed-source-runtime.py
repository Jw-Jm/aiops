#!/usr/bin/env python3
"""Owned local qualification. Tokens/keys stay in --private-dir, never in evidence."""
import argparse,json,os,ssl,subprocess,sys,time,urllib.request,urllib.error,uuid,shutil
from pathlib import Path
p=argparse.ArgumentParser();p.add_argument('--private-dir',required=True);p.add_argument('--evidence-dir',required=True);p.add_argument('--context',default='orbstack');p.add_argument('--runtime',action='store_true');p.add_argument('--victoria-live',action='store_true');a=p.parse_args()
private=Path(a.private_dir).expanduser().resolve();evidence=Path(a.evidence_dir).resolve();private.mkdir(mode=0o700,parents=True,exist_ok=True);evidence.mkdir(parents=True,exist_ok=True)
run_id='source-live-'+uuid.uuid4().hex[:10];work=private/run_id;work.mkdir(mode=0o700);ns='ops-'+run_id
root=Path(__file__).resolve().parents[2];owner={'run':run_id,'namespace':ns,'mainModified':False,'protectedSQLCleanup':'retained by existing test guard'}
def run(args,input=None,env=None):
 r=subprocess.run(args,input=input,stdout=subprocess.PIPE,stderr=subprocess.PIPE,env=env);assert r.returncode==0,f'{args[0]} {args[1]} failed (details kept private)';return r.stdout
kube=['kubectl','--context',a.context]
config=json.loads(run(kube+['config','view','--raw','--minify','-o','json']));kube_file=work/'kubeconfig.json';kube_file.write_text(json.dumps(config));kube_file.chmod(0o600)
env=os.environ.copy();env['KUBECONFIG']=str(kube_file);kube=['kubectl','--kubeconfig',str(kube_file)]
def kube_json(args):return json.loads(run(kube+args,env=env))
main_before=kube_json(['get','namespace','ops-system','-o','json'])['metadata']['uid'];cluster_uid=kube_json(['get','namespace','kube-system','-o','json'])['metadata']['uid'];owner['mainNamespaceUID']=main_before;owner['clusterUID']=cluster_uid
owned=[];container=None
try:
 objs=[{'apiVersion':'v1','kind':'Namespace','metadata':{'name':ns,'labels':{'ops.platform.test':run_id}}}]
 objs += [{'apiVersion':'v1','kind':'ServiceAccount','metadata':{'name':name,'namespace':ns,'labels':{'ops.platform.test':run_id}}} for name in ['ops-api','ops-worker','bao-reviewer']]
 objs += [{'apiVersion':'rbac.authorization.k8s.io/v1','kind':'ClusterRoleBinding','metadata':{'name':ns,'labels':{'ops.platform.test':run_id}},'roleRef':{'apiGroup':'rbac.authorization.k8s.io','kind':'ClusterRole','name':'system:auth-delegator'},'subjects':[{'kind':'ServiceAccount','name':'bao-reviewer','namespace':ns}]}]
 run(kube+['create','-f','-'],json.dumps({'apiVersion':'v1','kind':'List','items':objs}).encode(),env)
 for kind in ['namespace','clusterrolebinding']:
  uid=kube_json(['get',kind,ns,'-o','json'])['metadata']['uid'];owned.append((kind,ns,uid))
 for name in ['ops-api','ops-worker','bao-reviewer']:
  args=kube+['create','token',name,'-n',ns,'--duration=1h']
  if name!='bao-reviewer':args+=['--audience=openbao']
  path=work/(name+'.jwt');path.write_bytes(run(args,env=env).strip());path.chmod(0o600)
 key=work/'tls.key';cert=work/'tls.crt'
 run(['openssl','req','-x509','-newkey','rsa:2048','-nodes','-keyout',str(key),'-out',str(cert),'-days','1','-subj','/CN=localhost','-addext','subjectAltName=DNS:localhost,IP:127.0.0.1','-addext','basicConstraints=critical,CA:TRUE'])
 key.chmod(0o600);cert.chmod(0o600);(work/'data').mkdir(mode=0o700)
 (work/'bao.hcl').write_text('disable_mlock = true\napi_addr = "https://127.0.0.1:8200"\ncluster_addr = "https://127.0.0.1:8201"\nstorage "raft" {\n path = "/harness/data"\n node_id = "source-review"\n}\nlistener "tcp" {\n address = "0.0.0.0:8200"\n tls_cert_file = "/harness/tls.crt"\n tls_key_file = "/harness/tls.key"\n}\n')
 image=run(['docker','image','inspect','4ca9310dd2a5','--format','{{.Id}}']).decode().strip();owner['image']=image
 container=run(['docker','run','--pull=never','-d','--name',run_id,'--label','ops.platform.test='+run_id,'--user',f'{os.getuid()}:{os.getgid()}','-p','127.0.0.1::8200','-v',str(work)+':/harness',image,'server','-config=/harness/bao.hcl']).decode().strip();owner['containerID']=container
 binding=json.loads(run(['docker','inspect',container]))[0]['NetworkSettings']['Ports']['8200/tcp'][0];address='https://127.0.0.1:'+binding['HostPort'];tls=ssl.create_default_context(cafile=str(cert));token=''
 def request(path,body=None):
  req=urllib.request.Request(address+'/v1/'+path,data=None if body is None else json.dumps(body).encode(),headers={'Content-Type':'application/json',**({'X-Vault-Token':token} if token else {})})
  try:
   with urllib.request.urlopen(req,context=tls,timeout=10) as response:return json.load(response) if response.status!=204 else {}
  except urllib.error.HTTPError as e:raise RuntimeError(f'OpenBao {path} returned HTTP {e.code}') from None
 ready=False
 for _ in range(100):
  try:request('sys/seal-status');ready=True;break
  except Exception:time.sleep(.2)
 if not ready:(evidence/'openbao-startup.log').write_bytes(run(['docker','logs',container]))
 assert ready,'owned OpenBao did not become ready'
 initialized=request('sys/init',{'secret_shares':1,'secret_threshold':1});(work/'init.json').write_text(json.dumps(initialized));(work/'init.json').chmod(0o600)
 request('sys/unseal',{'key':initialized['keys_base64'][0]});token=initialized['root_token'];(work/'root.token').write_text(token);(work/'root.token').chmod(0o600)
 healthy=False
 for _ in range(100):
  try:request('sys/health');healthy=True;break
  except Exception:time.sleep(.2)
 assert healthy,'owned OpenBao did not complete unseal initialization'
 request('sys/mounts/transit',{'type':'transit'})
 for name in ['source-review','source-review-mfa','evidence-archive']:request('transit/keys/'+name,{'type':'aes256-gcm96','exportable':False,'allow_plaintext_backup':False})
 request('sys/auth/kubernetes',{'type':'kubernetes'})
 cluster=config['clusters'][0]['cluster'];import base64
 ca=base64.b64decode(cluster['certificate-authority-data']).decode();server=cluster['server']
 from urllib.parse import urlparse
 if urlparse(server).hostname in ('127.0.0.1','localhost'):
  nodes=kube_json(['get','nodes','-o','json']);ip=next(v['address'] for n in nodes['items'] for v in n['status']['addresses'] if v['type']=='InternalIP' and ':' not in v['address']);server='https://'+ip+':'+str(urlparse(server).port or 443)
 request('auth/kubernetes/config',{'kubernetes_host':server,'kubernetes_ca_cert':ca,'token_reviewer_jwt':(work/'bao-reviewer.jwt').read_text(),'disable_iss_validation':True,'disable_local_ca_jwt':True})
 env.update({'OPS_MANAGED_SOURCE_LIVE':'1','OPENBAO_ADDR':address,'OPENBAO_SERVER_NAME':'localhost','OPENBAO_CA_FILE':str(cert),'OPENBAO_SERVICE_DOMAIN':ns+'.svc.cluster.local','OPENBAO_SOURCE_TRANSIT_KEY':'source-review','OPS_SOURCE_BAO_ROOT_FILE':str(work/'root.token'),'OPS_SOURCE_API_TOKEN_FILE':str(work/'ops-api.jwt'),'OPS_SOURCE_WORKER_TOKEN_FILE':str(work/'ops-worker.jwt'),'OPENBAO_PROJECTED_TOKEN_FILE':str(work/'ops-api.jwt'),'GOMAXPROCS':'4'})
 env['SP03_TEST_DATABASE_URL']=(private/'postgres-test-url').read_text().strip()
 phases=[('./internal/integrations/openbao','TestSourceProjectedTransitLive','source-transit-live.log'),('./internal/app','TestSourceSealersActualProjectedIdentities','source-sealer-live.log')]
 if a.runtime:phases.append(('./test/integration','TestManagedSourceNativeRuntimeLive','source-managed-runtime-live.log'))
 if a.victoria_live:phases.append(('./test/integration','TestManagedVictoriaBackendAdmissionLive','source-managed-victoria-live.log'))
 results=[]
 for package,test,filename in phases:
  with (evidence/filename).open('w') as log:r=subprocess.run(['go','test','-race',package,'-run','^'+test+'$','-count=1','-v','-timeout=10m'],cwd=root,env=env,stdout=log,stderr=subprocess.STDOUT)
  results.append({'test':test,'exitCode':r.returncode,'evidence':filename});owner['checks']=results
  if r.returncode and package=='./internal/integrations/openbao':
   req=urllib.request.Request(address+'/v1/auth/kubernetes/login',data=json.dumps({'role':'ops-api-workload','jwt':(work/'ops-api.jwt').read_text()}).encode(),headers={'Content-Type':'application/json'})
   diagnostic={'role':request('auth/kubernetes/role/ops-api-workload').get('data',{}),'kubernetesHost':server}
   try:
    with urllib.request.urlopen(req,context=tls,timeout=10) as response:diagnostic.update({'status':response.status,'loginSucceeded':True})
   except urllib.error.HTTPError as error:diagnostic.update({'status':error.code,'errors':json.load(error).get('errors',[])})
   for secret in [(work/name).read_text().strip() for name in ['ops-api.jwt','ops-worker.jwt','bao-reviewer.jwt','root.token']]:
    diagnostic=json.loads(json.dumps(diagnostic).replace(secret,'[REDACTED]'))
   (evidence/'login-diagnostic.json').write_text(json.dumps(diagnostic,indent=2)+'\n')
  assert r.returncode==0,f'{test} failed; see retained evidence'
 owner['status']='passed'
except Exception as e:
 owner['status']='failed';owner['failure']=str(e)
 if container and (not owner.get('checks') or owner['checks'][-1]['test']=='TestSourceProjectedTransitLive'):
  log=subprocess.run(['docker','logs',container],stdout=subprocess.PIPE,stderr=subprocess.STDOUT).stdout.decode(errors='replace')
  for f in work.iterdir():
   if f.suffix=='.jwt' or f.name=='root.token':log=log.replace(f.read_text().strip(),'[REDACTED]')
  (evidence/'openbao-failure.log').write_text(log)
 raise
finally:
 if container:
  info=json.loads(run(['docker','inspect',container]))[0]
  assert info['Id']==container and info['Config']['Labels'].get('ops.platform.test')==run_id,'container cleanup owner changed'
  run(['docker','rm','-f',container]);owner['containerRemoved']=True
 for kind,name,uid in reversed(owned):
  obj=kube_json(['get',kind,name,'-o','json']);assert obj['metadata']['uid']==uid and obj['metadata']['labels'].get('ops.platform.test')==run_id,'Kubernetes cleanup owner changed'
  path=('/api/v1/namespaces/' if kind=='namespace' else '/apis/rbac.authorization.k8s.io/v1/clusterrolebindings/')+name
  run(kube+['delete','--raw',path,'-f','-'],json.dumps({'apiVersion':'v1','kind':'DeleteOptions','preconditions':{'uid':uid}}).encode(),env)
 owner['ownedKubernetesRemoved']=True;owner['mainNamespaceUIDAfter']=kube_json(['get','namespace','ops-system','-o','json'])['metadata']['uid'];assert owner['mainNamespaceUIDAfter']==main_before,'main namespace changed'
 secrets=[f.read_bytes().strip() for f in work.iterdir() if f.suffix=='.jwt' or f.name in ['root.token','tls.key']]
 leaked=[f.name for f in evidence.rglob('*') if f.is_file() and any(secret and secret in f.read_bytes() for secret in secrets)]
 owner['privateMaterialAbsentFromEvidence']=not leaked
 assert not leaked,'private harness material leaked to evidence filenames: '+','.join(leaked)
 (evidence/'source-managed-live-owner.json').write_text(json.dumps(owner,indent=2)+'\n')
 shutil.rmtree(work)
 print(json.dumps({'status':owner['status'],'checks':owner.get('checks',[]),'mainModified':False,'ownedCleanup':True}))
