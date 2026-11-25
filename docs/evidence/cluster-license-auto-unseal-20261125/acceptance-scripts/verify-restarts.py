from pathlib import Path
import json,subprocess,time,ssl,urllib.request,importlib.util,hashlib,datetime,sys
r=Path.cwd()/'artifacts/current-release';w=r/'license-acceptance';e=w/'evidence';p=Path.home()/'.local/share/ops-platform/current-release-20261124';k=['kubectl','--context','orbstack'];tool=r/'tools/opsctl';spec=importlib.util.spec_from_file_location('direct',e/'native-api-direct.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);cluster=json.loads((w/'business-values.json').read_text())['sp04']['clusters'][0]['ClusterUID'];names=['ops-api-','ops-worker-','ops-web-','ops-postgresql-','ops-openbao-','ops-seaweedfs-','ops-victoria-metrics-','ops-victoria-logs-','ops-vmalert-','ops-kube-state-metrics-','ops-log-collector-']
def native(args):return subprocess.check_output(k+['--request-timeout=5s']+args,stderr=subprocess.PIPE,timeout=12)
def pods():return json.loads(native(['-n','ops-system','get','pods','-o','json']))['items']
def expectedPods():return [v for v in pods()if not v['metadata'].get('deletionTimestamp')and any(v['metadata']['name'].startswith(n)for n in names)]
def counters():return {v['metadata']['uid']:{c['name']:c['restartCount']for c in v['status'].get('containerStatuses',[])}for v in expectedPods()}
def ids():
 ns=json.loads(native(['get','ns','ops-system','-o','json']));cm=json.loads(native(['-n','ops-system','get','cm','ops-platform-license','-o','json']));secret=json.loads(native(['-n','ops-system','get','secret','ops-openbao-auto-unseal','-o','json']));claims=json.loads(native(['-n','ops-system','get','pvc','-o','json']))['items'];tenant=json.loads(native(['-n','ops-system','exec','ops-postgresql-0','--','psql','-U','ops_bootstrap','-d','ops','-At','-c',"SELECT json_build_object('tenants',(SELECT json_agg(tenant_id ORDER BY tenant_id)FROM platform.tenants),'accounts',(SELECT json_agg(user_id ORDER BY user_id)FROM identity.accounts))"]))
 return {'clusterUID':native(['get','ns','kube-system','-o','jsonpath={.metadata.uid}']).decode(),'namespaceUID':ns['metadata']['uid'],'installationId':ns['metadata']['labels']['ops.platform.io/installation-id'],'sealSecretUID':secret['metadata']['uid'],'keyId':json.loads((p/'openbao-static-backup.json').read_text())['keyId'],'licenseSHA256':'sha256:'+hashlib.sha256(cm['data']['license'].encode()).hexdigest(),'claimUIDs':sorted(c['metadata']['uid']for c in claims),'business':tenant}
def ready():
 values=expectedPods()
 if len(values)!=12 or not all(v['status']['phase']=='Running'and v['status'].get('containerStatuses')and all(c['ready']for c in v['status']['containerStatuses'])for v in values):return False
 with m.API()as api:
  api.cookie='';api.login((p/'administrator-password').read_text());api.session();assert api.call('GET','/api/v1/license/status')['data']['status']=='ACTIVE';data=api.call('GET','/api/v1/resources?clusterUid='+cluster+'&limit=1')['data'];assert (data if isinstance(data,list)else data.get('items',[]));api.call('GET','/api/v1/overview?clusterUid='+cluster)
  for fact in json.loads((e/'fault-archive-read.json').read_text())['facts']:
   item=api.call('GET','/api/v1/evidence/'+fact['evidenceId']+'?clusterUid='+cluster)['data'];assert item['archiveRef']==fact['archiveRef'] and item['contentDigest']==fact['contentDigest'] and item['replayState']=='archived_verified'
 return True
baseline=ids();result={'payloadDigest':json.loads((r/'arm64/bundle.lock.json').read_text())['payload']['digest'],'baseline':baseline,'startedAt':datetime.datetime.now(datetime.timezone.utc).isoformat(),'cases':[]};mode=sys.argv[1]if len(sys.argv)>1 else'all'
def recover(name,start):
 error=''
 while time.monotonic()-start<300:
  try:
   if ready():break
  except Exception as err:error=type(err).__name__
  time.sleep(3)
 else:raise AssertionError(name+' exceeded recovery target: '+error)
 elapsed=round(time.monotonic()-start,2);print(name+' business recovered in '+str(elapsed)+'s; starting five-minute stability observation.',flush=True);after=ids();assert after==baseline;counts=counters();observe=time.monotonic()
 with m.API()as api:
  api.cookie='';api.login((p/'administrator-password').read_text());api.session()
  for fact in json.loads((e/'fault-archive-read.json').read_text())['facts']:
   item=api.call('GET','/api/v1/evidence/'+fact['evidenceId']+'?clusterUid='+cluster)['data'];assert item['archiveRef']==fact['archiveRef'] and item['contentDigest']==fact['contentDigest'] and item['replayState']=='archived_verified'
 bao=json.loads(native(['-n','ops-system','exec','ops-openbao-0','--','bao','status','-format=json','-tls-skip-verify']));assert bao['initialized'] and not bao['sealed']
 while time.monotonic()-observe<300:
  assert counters()==counts,name+' unexpected restart during stable observation';assert all(v['status']['phase']=='Running'and all(c['ready']for c in v['status'].get('containerStatuses',[]))for v in expectedPods());time.sleep(10)
 assert ids()==baseline and ready(),name+' business or identity changed at stable-window end'
 bao=json.loads(native(['-n','ops-system','exec','ops-openbao-0','--','bao','status','-format=json','-tls-skip-verify']));assert bao['initialized'] and not bao['sealed']
 case={'case':name,'completedAt':datetime.datetime.now(datetime.timezone.utc).isoformat(),'after':after,'podUIDs':{v['metadata']['name']:v['metadata']['uid']for v in expectedPods()},'restartCounts':counts,'openbaoInitialized':True,'openbaoSealed':False,'originalProtectedEvidenceRead':True,'recoveredWithinSeconds':elapsed,'observedStableSeconds':round(time.monotonic()-observe,1),'identitiesLicenseAndDataUnchanged':True,'manualUnsealCalls':0,'licenseReactivationCalls':0,'directHTTPSBusinessPassed':True,'restartCountsStable':True};result['cases'].append(case);(e/('restart-acceptance-'+mode+'.json')).write_text(json.dumps(result,indent=2)+'\n');print(name+' recovered in '+str(elapsed)+'s and remained stable for five minutes.',flush=True)
if mode in ['all','pods']:
 old=json.loads(native(['-n','ops-system','get','pod','ops-openbao-0','-o','json']));start=time.monotonic();subprocess.run(k+['delete','--raw=/api/v1/namespaces/ops-system/pods/ops-openbao-0','-f','-'],input=json.dumps({'apiVersion':'v1','kind':'DeleteOptions','preconditions':{'uid':old['metadata']['uid']}}).encode(),check=True,capture_output=True);recover('OpenBao Pod reconstruction',start)
if mode in ['all','pods','rolling']:
 start=time.monotonic()
 for name in ['ops-api','ops-worker','ops-web']:
  subprocess.run(k+['-n','ops-system','rollout','restart','deployment/'+name],check=True,capture_output=True);subprocess.run(k+['-n','ops-system','rollout','status','deployment/'+name,'--timeout=180s'],check=True,capture_output=True)
 recover('API Worker Web rolling restart',start)
if mode in ['all','orbstack']:
 for cycle in [1,2]:
  subprocess.run(['orbctl','stop'],check=True,capture_output=True);subprocess.run(['orbctl','start'],check=True,capture_output=True)
  for _ in range(180):
   try:
    nodes=json.loads(native(['get','nodes','-o','json']))['items']
    if nodes and all(any(c['type']=='Ready'and c['status']=='True'for c in n['status']['conditions'])for n in nodes):break
   except Exception:pass
   time.sleep(2)
  else:raise AssertionError('Kubernetes did not recover after OrbStack start')
  recover('OrbStack stop-start '+str(cycle),time.monotonic())
if mode=='host':
 expected=json.loads((e/'host-reboot-baseline.json').read_text());boot=subprocess.check_output(['sysctl','-n','kern.boottime']).decode().strip();assert boot!=expected['hostKernelBootTime'],'Actual host boot time has not changed; R04 cannot pass';assert expected['payloadDigest']==result['payloadDigest'];baseline=expected['installationBaseline'];result['baseline']=baseline;result['hostKernelBootTimeBefore']=expected['hostKernelBootTime'];result['hostKernelBootTimeAfter']=boot;result['recoveryTimingBasis']='verification start after reconnect; host boot-to-Kubernetes availability was not continuously observed';recover('Actual host reboot',time.monotonic())
print('Requested native restart acceptance finished.',flush=True)
