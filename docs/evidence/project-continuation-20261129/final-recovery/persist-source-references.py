# Operator-only acceptance against the explicitly owned context and signed extracted materials.
import os
os.environ['KUBECONFIG']='/Users/mssc/.local/share/ops-platform/acceptance-20261130-5h/kubeconfig'
from pathlib import Path
import json,subprocess,socket,ssl,http.client,time,os
os.umask(0o077);r=Path('/Users/mssc/Documents/Code/ops/platform/artifacts/current-release/project-advance-20261129');p=Path('/Users/mssc/.local/share/ops-platform/acceptance-20261130-5h');host='ops-openbao.ops-system.svc.cluster.local';pf=subprocess.Popen(['kubectl','--context','kind-ops-acceptance-20261130','-n','ops-system','port-forward','svc/ops-openbao','28200:8200'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
try:
 for _ in range(100):
  try:s=socket.create_connection(('127.0.0.1',28200),1);s.close();break
  except OSError:time.sleep(.2)
 context=ssl.create_default_context(cafile=str(p/'openbao-ca.pem'));token=json.loads((p/'openbao-recovery.json').read_text())['rootToken']
 def request(method,path,body=None):
  c=http.client.HTTPSConnection(host,8200,context=context,timeout=20);c.sock=context.wrap_socket(socket.create_connection(('127.0.0.1',28200),5),server_hostname=host);c.request(method,path,body=json.dumps(body)if body is not None else None,headers={'X-Vault-Token':token,'Content-Type':'application/json'});v=c.getresponse();raw=v.read();assert v.status in (200,204),'Fixed source secret endpoint refused';c.close();return json.loads(raw)if raw else {}
 mounts=request('GET','/v1/sys/mounts')['data']
 if 'secret/'not in mounts:request('POST','/v1/sys/mounts/secret',{'type':'kv','options':{'version':'2'}})
 else:assert mounts['secret/']['type']=='kv' and mounts['secret/']['options']['version']=='2'
 b=json.loads((r/'business-values.json').read_text());c=b['sp04']['clusters'][0];entries={'kubernetes':{'endpoint':c['Endpoint'],'credentialMode':'projected short-lived Kubernetes service account token','serviceAccount':'ops-worker','namespace':'ops-system','clusterUid':c['ClusterUID']}}
 sources=json.loads((p/'victoria-private.json').read_text())['sources']
 for name,cred,binding in zip(('victoriametrics','victorialogs'),sources,b['sp04']['sources']):entries[name]={'endpoint':binding['Binding']['Endpoint'],'username':cred['username'],'password':cred['password'],'ca':cred['ca']}
 report=[]
 for name,data in entries.items():
  request('POST','/v1/secret/data/ops/current/'+name,{'data':data});version=request('GET','/v1/secret/data/ops/current/'+name)['data'];assert version['data']==data;report.append({'authRef':'openbao://secret/data/ops/current/'+name,'version':version['metadata']['version'],'readBackVerified':True,'secretValuesRecorded':False})
 (Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/project-continuation-20261129/final-recovery/source-reference-storage.json')).write_text(json.dumps(report,indent=2)+'\n');print('Three declared source references stored and verified in OpenBao; no secret values recorded.')
finally:pf.terminate();pf.wait(timeout=10)
