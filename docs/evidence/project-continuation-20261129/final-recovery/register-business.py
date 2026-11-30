# Operator-only acceptance against the explicitly owned context and signed extracted materials.
import os
os.environ['KUBECONFIG']='/Users/mssc/.local/share/ops-platform/acceptance-20261130-5h/kubeconfig'
import importlib.util,json
from pathlib import Path
spec=importlib.util.spec_from_file_location('native_api',Path(__file__).with_name('native-api.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
r=m.r;p=m.p
with m.API()as api:
 b=json.loads((r/'business-values.json').read_text());s=api.session();tenant=s['tenantId'];c=b['sp04']['clusters'][0]
 cluster=api.write('cluster-registration.json','cluster_administration','POST','/api/v1/admin/clusters',{'actualVersions':{'kubernetes':__import__('yaml').safe_load((r/'profile-resolved.yaml').read_text())['kubernetes']['version']},'apiEndpointRef':'openbao://secret/data/ops/current/kubernetes','capabilities':{'kubernetes':True},'clusterUid':c['ClusterUID'],'displayName':'ARM64 独立离线验收','distribution':'kubernetes'})
 src=api.write('source-kubernetes.json','source_administration','POST','/api/v1/admin/source-registrations',{'sourceType':'kubernetes','instanceKey':c['BackendLogicalID'],'clusterId':cluster['clusterId'],'authRef':'openbao://secret/data/ops/current/kubernetes','allowedSchemas':['finding-envelope/v1','finding-envelope/v2'],'backendLogicalId':c['BackendLogicalID'],'dataScopeMapping':{'scopes':{'cluster':[c['ClusterUID']],'namespace':c['Namespaces']}}})
 c['SourceID']=src['sourceId']
 for source in b['sp04']['sources']:
  v=source['Binding'];name=source['Name'];src=api.write('source-'+name+'.json','source_administration','POST','/api/v1/admin/source-registrations',{'sourceType':v['SourceType'],'instanceKey':v['BackendLogicalID'],'clusterId':cluster['clusterId'],'authRef':'openbao://secret/data/ops/current/'+name,'allowedSchemas':['finding-envelope/v2'],'backendLogicalId':v['BackendLogicalID'],'dataScopeMapping':v['ScopeMapping']});v['SourceID']=src['sourceId']
 first=json.loads((Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/project-continuation-20261129/final-recovery/first-tenant-native.json')).read_text());users=api.call('GET','/api/v1/admin/users')['data'];users=users if isinstance(users,list)else users['items'];user=next(u for u in users if u['userId']==first['userId'])
 api.write('operator-grant.json','user_administration','POST','/api/v1/admin/role-bindings',{'userId':user['userId'],'role':'operator','scope':{'clusterUids':[c['ClusterUID']],'namespaces':c['Namespaces']},'expectedAuthorizationVersion':user['revocation']['authorizationVersion'],'reason':'ARM64 离线安装验收：限定本机集群及明确声明的命名空间'})
 api.login((p/'administrator-password').read_text());api.session()
 current=json.loads((r/'business-values.json').read_text())
 for dst,src in zip(b['sp04']['sources'],current['sp04']['sources']):dst['ScopeProbe']=src['ScopeProbe']
 (r/'business-values.json').write_text(json.dumps(b,indent=2)+'\n')
print('Actual cluster, source identities and scoped operator role registered through formal APIs.')
