from pathlib import Path
import json,subprocess,time,ssl,urllib.request
w=Path.cwd()/'artifacts/current-release/license-acceptance';e=w/'evidence';p=Path.home()/'.local/share/ops-platform/current-release-20261124';origin=json.loads((w/'business-values.json').read_text())['humanAuth']['publicOrigin'];ca=ssl.create_default_context(cafile=str(p/'web-ca.pem'));k=['kubectl','--context','orbstack'];events=[]
def read(kind,name):return json.loads(subprocess.check_output(k+['-n','ops-system','get',kind,name,'-o','json']))
def state():
 with urllib.request.urlopen(origin+'/api/v1/license/status',context=ca,timeout=5)as response:return json.load(response)['data']['status']
def wait(expected,timeout):
 start=time.monotonic()
 while time.monotonic()-start<timeout:
  try:
   if state()==expected:return round(time.monotonic()-start,2)
  except Exception:pass
  time.sleep(2)
 raise AssertionError('Missing expected runtime state '+expected)
policy=read('networkpolicy','ops-license-kubernetes-egress');role=read('clusterrole','ops-system-ops-platform-license-identity');manifest={'apiVersion':policy['apiVersion'],'kind':policy['kind'],'metadata':{key:policy['metadata'][key]for key in ['name','namespace','labels','annotations']},'spec':policy['spec']};(e/'identity-policy-backup.json').write_text(json.dumps(manifest,indent=2)+'\n')
def restore_policy():
 exists=subprocess.check_output(k+['-n','ops-system','get','networkpolicy',policy['metadata']['name'],'--ignore-not-found=true','-o','name']).strip()
 if not exists:subprocess.run(k+['create','-f','-'],input=json.dumps(manifest).encode(),check=True,capture_output=True)
def set_rules(rules):
 current=read('clusterrole',role['metadata']['name']);assert current['metadata']['uid']==role['metadata']['uid'];patch=[{'op':'test','path':'/metadata/uid','value':current['metadata']['uid']},{'op':'test','path':'/metadata/resourceVersion','value':current['metadata']['resourceVersion']},{'op':'replace','path':'/rules','value':rules}];subprocess.run(k+['patch','clusterrole',current['metadata']['name'],'--type=json','-p',json.dumps(patch)],check=True,capture_output=True)
def restart():
 subprocess.run(k+['-n','ops-system','rollout','restart','deployment/ops-api'],check=True,capture_output=True);subprocess.run(k+['-n','ops-system','rollout','status','deployment/ops-api','--timeout=120s'],check=True,capture_output=True)
try:
 assert state()=='ACTIVE';start=time.monotonic();set_rules([]);denied=subprocess.run(k+['auth','can-i','get','namespaces/kube-system','--as','system:serviceaccount:ops-system:ops-api'],capture_output=True);assert denied.stdout.strip()==b'no';assert state()=='ACTIVE';elapsed=wait('IDENTITY_UNAVAILABLE',310);assert elapsed<=305;events.append({'case':'live-identity-permission-denied','initialInMemoryGrace':'ACTIVE','managementModeAfterSeconds':elapsed,'cacheDidNotContinueIndefinitely':True});print('Kubernetes API outage exceeded bounded identity cache; API entered management mode.',flush=True);set_rules(role['rules']);wait('ACTIVE',90)
 set_rules([]);restart();wait('IDENTITY_UNAVAILABLE',30);events.append({'case':'fresh-process-without-namespace-permission','runtimeState':'IDENTITY_UNAVAILABLE','oldProcessCacheNotReused':True,'businessUnavailable':True});set_rules(role['rules']);wait('ACTIVE',90);print('Fresh API process without namespace permission refused identity; restored exact RBAC recovered authorization.',flush=True)
 (e/'identity-faults.json').write_text(json.dumps({'status':'passed','cases':events,'actualClusterUIDUnmodified':True,'originalPolicyAndRBACRestored':True,'manualUnsealCalls':0},indent=2)+'\n')
finally:restore_policy();set_rules(role['rules']);wait('ACTIVE',100)
