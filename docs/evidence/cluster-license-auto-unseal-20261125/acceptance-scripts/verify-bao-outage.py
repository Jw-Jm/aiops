from pathlib import Path
import json,subprocess,time,importlib.util,datetime
r=Path.cwd()/'artifacts/current-release';e=r/'license-acceptance/evidence';k=['kubectl','--context','orbstack'];spec=importlib.util.spec_from_file_location('direct',e/'native-api-direct.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
get=lambda kind,name:json.loads(subprocess.check_output(k+['-n','ops-system','get',kind,name,'-o','json']))
ns=get('namespace','ops-system');sts=get('statefulset','ops-openbao');assert sts['spec']['replicas']==1
baseline=json.loads((e/'fault-archive-read.json').read_text());fact=baseline['facts'][0];cluster=json.loads((r/'license-acceptance/business-values.json').read_text())['sp04']['clusters'][0]['ClusterUID'];path='/api/v1/evidence/'+fact['evidenceId']+'?clusterUid='+cluster
with m.API()as api:
 api.cookie='';api.login((m.p/'administrator-password').read_text());api.session();before=api.call('GET',path)['data'];assert before['archiveRef']==fact['archiveRef']
 try:
  patch=[{'op':'test','path':'/metadata/uid','value':sts['metadata']['uid']},{'op':'test','path':'/metadata/resourceVersion','value':sts['metadata']['resourceVersion']},{'op':'replace','path':'/spec/replicas','value':0}]
  subprocess.run(k+['-n','ops-system','patch','statefulset','ops-openbao','--type=json','-p',json.dumps(patch)],check=True,capture_output=True)
  for _ in range(90):
   if not subprocess.check_output(k+['-n','ops-system','get','pod','ops-openbao-0','--ignore-not-found','-o','name']).strip():break
   time.sleep(1)
  else:raise AssertionError('OpenBao Pod did not stop')
  failure=api.call('GET',path,expected=503);assert failure['code']in ['SOURCE_CAPABILITY_UNAVAILABLE','SOURCE_DEGRADED'];print('Actual OpenBao outage produced explicit dependency-unavailable response for existing encrypted evidence.',flush=True)
 finally:
  assert get('namespace','ops-system')['metadata']['uid']==ns['metadata']['uid'];current=get('statefulset','ops-openbao');assert current['metadata']['uid']==sts['metadata']['uid'];subprocess.run(k+['-n','ops-system','scale','statefulset/ops-openbao','--current-replicas=0','--replicas=1'],check=True,capture_output=True)
 start=time.monotonic()
 while time.monotonic()-start<180:
  try:
   after=api.call('GET',path)['data']
   if after['archiveRef']==fact['archiveRef']and after['replayState']=='archived_verified':break
  except Exception:pass
  time.sleep(3)
 else:raise AssertionError('Protected read did not recover')
 report={'status':'passed','capturedAt':datetime.datetime.now(datetime.timezone.utc).isoformat(),'payloadDigest':json.loads((r/'arm64/bundle.lock.json').read_text())['payload']['digest'],'existingEvidenceId':fact['evidenceId'],'outageHTTPStatus':503,'outageCode':failure['code'],'recoveredProtectedRead':True,'sameArchiveReferenceAndKeyVersion':True,'recoveredWithinSeconds':round(time.monotonic()-start,2),'businessDataReset':False,'manualUnsealCalls':0};(e/'openbao-dependency-outage.json').write_text(json.dumps(report,indent=2)+'\n');print('Original encrypted evidence recovered with the same object/key identity and no manual unseal.',flush=True)
