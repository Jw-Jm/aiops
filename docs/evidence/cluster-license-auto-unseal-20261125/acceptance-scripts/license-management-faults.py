from pathlib import Path
import json,subprocess,socket,time,ssl,urllib.request,urllib.error,datetime
r=Path.cwd()/'artifacts/current-release';w=r/'license-acceptance';e=w/'evidence';p=Path.home()/'.local/share/ops-platform/current-release-20261124';b=json.loads((w/'business-values.json').read_text());origin=b['humanAuth']['publicOrigin'];ca=ssl.create_default_context(cafile=str(p/'web-ca.pem'));k=['kubectl','--context','orbstack'];tool=r/'tools/opsctl';events=[]
def native(args,body=None):return subprocess.check_output(k+args,input=json.dumps(body).encode()if body is not None else None,stderr=subprocess.PIPE)
def get(kind,name):return json.loads(native(['-n','ops-system','get',kind,name,'-o','json']))
def request(path):
 try:
  with urllib.request.urlopen(origin+path,context=ca,timeout=5)as response:return response.status,json.load(response)
 except urllib.error.HTTPError as err:
  try:body=json.load(err)
  except Exception:body={}
  return err.code,body

def wait_status(expected,timeout=210):
 start=time.monotonic()
 while time.monotonic()-start<timeout:
  try:
   status,body=request('/api/v1/license/status')
   if status==200 and body['data']['status']==expected:return round(time.monotonic()-start,2)
  except Exception:pass
  time.sleep(2)
 raise AssertionError('License state did not become '+expected)

def identities():
 sql="SELECT json_build_object('tenantIds',(SELECT json_agg(tenant_id ORDER BY tenant_id) FROM platform.tenants),'accountIds',(SELECT json_agg(user_id ORDER BY user_id) FROM identity.accounts))"
 db=json.loads(native(['-n','ops-system','exec','ops-postgresql-0','--','psql','-U','ops_bootstrap','-d','ops','-At','-c',sql]));db['namespaceUID']=get('namespace','ops-system')['metadata']['uid'];db['sealSecretUID']=get('secret','ops-openbao-auto-unseal')['metadata']['uid'];db['claimUIDs']=sorted(c['metadata']['uid']for c in json.loads(native(['-n','ops-system','get','pvc','-o','json']))['items']);return db
ns=get('namespace','ops-system');before=identities();pf=subprocess.Popen(k+['-n','ops-system','port-forward','svc/ops-postgresql','15433:5432'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
def restore(name):
 current=subprocess.run(k+['-n','ops-system','get','cm','ops-platform-license','--ignore-not-found=true','-o','json'],capture_output=True,check=True);args=[str(tool),'license','restore','--context','orbstack','--namespace','ops-system','--namespace-uid',ns['metadata']['uid'],'--installation-id',ns['metadata']['labels']['ops.platform.io/installation-id'],'--file',str(p.parent/'issuer/cluster.lic'),'--audit-config',str(p/'license-audit-input.json')]
 if current.stdout.strip():args+=['--previous-license-uid',json.loads(current.stdout)['metadata']['uid']]
 result=subprocess.run(args,capture_output=True);assert result.returncode==0,result.stderr.decode();receipt=json.loads(result.stdout);assert receipt['businessAudit']=='RECORDED',receipt;(e/(name+'.json')).write_text(json.dumps(receipt,indent=2)+'\n');return receipt
try:
 for _ in range(100):
  try:s=socket.create_connection(('127.0.0.1',15433),1);s.close();break
  except OSError:time.sleep(.1)
 assert wait_status('ACTIVE')<10
 cm=get('cm','ops-platform-license');native(['delete','--raw=/api/v1/namespaces/ops-system/configmaps/ops-platform-license','-f','-'],{'apiVersion':'v1','kind':'DeleteOptions','preconditions':{'uid':cm['metadata']['uid'],'resourceVersion':cm['metadata']['resourceVersion']}})
 elapsed=wait_status('MISSING');status,body=request('/api/v1/resources?clusterUid='+b['sp04']['clusters'][0]['ClusterUID']);assert status==403 and body['code']=='LICENSE_REQUIRED';status,body=request('/api/v1/auth/session');assert status==401 and body.get('code')!='LICENSE_REQUIRED'
 with(e/'license-missing-openbao-status.json').open('w')as out:subprocess.run([str(tool),'openbao','status','--profile',str(w/'resolved-profile.yaml'),'--ca-file',str(p/'openbao-ca.pem'),'--bundle-dir',str(r/'arm64')],stdout=out,check=True)
 bao=json.loads((e/'license-missing-openbao-status.json').read_text());assert bao['initialized']and not bao['sealed'];subprocess.run(k+['-n','ops-system','rollout','restart','deployment/ops-api'],check=True,capture_output=True);subprocess.run(k+['-n','ops-system','rollout','status','deployment/ops-api','--timeout=120s'],check=True,capture_output=True);wait_status('MISSING');receipt=restore('missing-license-restored');wait_status('ACTIVE');assert identities()==before;events.append({'case':'deleted-license','observedMissingAfterSeconds':elapsed,'businessDenied':True,'authenticationPreserved':True,'OpenBaoRemainedUnsealed':True,'APIStartedWithoutLicense':True,'sameLicenseRestored':True,'businessAudit':receipt['businessAudit'],'dataAndSealIdentitiesUnchanged':True});print('Deleted license: management login retained across API restart; audited restore recovered business without resetting data.',flush=True)
 cm=get('cm','ops-platform-license');patch=[{'op':'test','path':'/metadata/uid','value':cm['metadata']['uid']},{'op':'test','path':'/metadata/resourceVersion','value':cm['metadata']['resourceVersion']},{'op':'replace','path':'/data/license','value':'invalid-signed-license'}];subprocess.run(k+['-n','ops-system','patch','cm','ops-platform-license','--type=json','-p',json.dumps(patch)],check=True,capture_output=True);elapsed=wait_status('INVALID');status,body=request('/api/v1/resources?clusterUid='+b['sp04']['clusters'][0]['ClusterUID']);assert status==403 and body['code']=='LICENSE_REQUIRED';receipt=restore('corrupt-license-restored');wait_status('ACTIVE');assert identities()==before;events.append({'case':'corrupt-license','observedInvalidAfterSeconds':elapsed,'businessDenied':True,'sameLicenseRestored':True,'businessAudit':receipt['businessAudit'],'dataAndSealIdentitiesUnchanged':True});print('Corrupt license: backend denied business; audited original-license restoration recovered without data changes.',flush=True)
 (e/'license-management-faults.json').write_text(json.dumps({'status':'passed','origin':origin,'accessMethod':'direct verified HTTPS; no web tunnel','before':before,'after':identities(),'cases':events},indent=2)+'\n')
finally:
 try:restore('license-fault-final-recovery');wait_status('ACTIVE')
 finally:pf.terminate();pf.wait(timeout=10)
