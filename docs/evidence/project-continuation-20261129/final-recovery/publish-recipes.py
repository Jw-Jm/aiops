# Operator-only acceptance against the explicitly owned context and signed extracted materials.
import os
os.environ['KUBECONFIG']='/Users/mssc/.local/share/ops-platform/acceptance-20261130-5h/kubeconfig'
from pathlib import Path
import importlib.util,json,base64,hashlib
from cryptography.hazmat.primitives.serialization import load_pem_private_key
spec=importlib.util.spec_from_file_location('native_api',Path(__file__).with_name('native-api.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
def canonical(v):return json.dumps(v,ensure_ascii=False,sort_keys=True,separators=(',',':')).encode()
key=load_pem_private_key((m.p/'registry-signing-key.pem').read_bytes(),password=None);cluster=json.loads((Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/project-continuation-20261129/final-recovery/cluster-registration.json')).read_text())['data']
names=['pod-probe-failure','pod-crashloop-failure','node-failure','pvc-csi-failure','pod-image-pull-failure','pod-oom-failure','service-no-endpoints','deployment-rollout-stuck','pod-scheduling-failure']
with m.API()as api:
 api.cookie='';api.login((m.p/'administrator-password').read_text());tenant=api.session()['tenantId']
 for name in names:
  paths=sorted((Path('recipes')/name).glob('v*/recipe.yaml'));content=json.loads(paths[-1].read_text());kind='recipe';prefix='registry-'+name
  draft=api.write(prefix+'-draft.json','registry_administration','POST','/api/v1/admin/registry-drafts',{'kind':kind,'logicalName':name,'content':content})
  payload={'domain':'ops-config-registry/v1','tenantId':tenant,'kind':kind,'logicalName':name,'schemaId':'https://ops.local/schemas/'+content['schemaVersion'],'digest':'sha256:'+hashlib.sha256(canonical(content)).hexdigest()}
  published=api.write(prefix+'-publication.json','registry_administration','POST','/api/v1/admin/registry-drafts/'+draft['draftId']+':publish',{'expectedRevision':draft['revision'],'signature':base64.b64encode(key.sign(canonical(payload))).decode(),'signerKeyId':'owned-acceptance'})
  api.write(prefix+'-activation.json','registry_administration','POST','/api/v1/admin/registry-activations',{'kind':kind,'logicalName':name,'versionId':published['versionId'],'scopeType':'cluster','clusterId':cluster['clusterId'],'expectedRevision':0},200)
  print('Signed recipe active: '+name,flush=True)
print('All nine Kubernetes fault recipes published and activated for the exact local cluster.',flush=True)
