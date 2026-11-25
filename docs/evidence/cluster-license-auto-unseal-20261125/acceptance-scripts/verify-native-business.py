from pathlib import Path
import json,importlib.util,time,hashlib
r=Path.cwd()/'artifacts/current-release/license-acceptance';e=r/'evidence';s=importlib.util.spec_from_file_location('api',e/'native-api-direct.py');m=importlib.util.module_from_spec(s);s.loader.exec_module(m);cluster=json.loads((r/'business-values.json').read_text())['sp04']['clusters'][0]['ClusterUID'];reports=[]
with m.API()as api:
 api.login((m.p/'administrator-password').read_text());api.session()
 paths=['/api/v1/overview?clusterUid='+cluster,'/api/v1/resources?clusterUid='+cluster+'&limit=10','/api/v1/findings?clusterUid='+cluster,'/api/v1/incidents?clusterUid='+cluster,'/api/v1/capabilities?clusterUid='+cluster]
 for path in paths:
  for attempt in range(20):
   try:body=api.call('GET',path);break
   except AssertionError:
    if attempt==19:raise
    time.sleep(3)
  data=body.get('data',body);report=dict(path=path,status=200,responseSHA256='sha256:'+hashlib.sha256(json.dumps(body,sort_keys=True).encode()).hexdigest(),dataKeys=list(data)if isinstance(data,dict)else[])
  if path.startswith('/api/v1/resources'):
   items=data if isinstance(data,list)else data.get('items',[]);assert items,'Real resource graph returned no authorized resources';report['returnedResources']=len(items)
  if '/capabilities'in path:(e/'final-platform-capabilities.json').write_text(json.dumps(body,indent=2)+'\n')
  if '/overview?'in path:(e/'final-overview.json').write_text(json.dumps(body,indent=2)+'\n')
  reports.append(report)
(e/'final-native-business.json').write_text(json.dumps(dict(status='passed',checks=reports,scope='Authenticated native reads, live resource graph, findings/incidents and capability state; model inference untested'),indent=2)+'\n');print('Five authenticated native business reads passed, including a nonempty live resource graph.')
