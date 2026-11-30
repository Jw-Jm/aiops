# Operator-only acceptance against the explicitly owned context and signed extracted materials.
import os
os.environ['KUBECONFIG']='/Users/mssc/.local/share/ops-platform/acceptance-20261130-final/kubeconfig'
from pathlib import Path
import importlib.util,json,base64,hashlib
from cryptography.hazmat.primitives.serialization import load_pem_private_key
spec=importlib.util.spec_from_file_location('native_api',Path(__file__).with_name('native-api.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
def canonical(v):return json.dumps(v,ensure_ascii=False,sort_keys=True,separators=(',',':')).encode()
key=load_pem_private_key((m.p/'registry-signing-key.pem').read_bytes(),password=None);b=json.loads((m.r/'business-values.json').read_text())
content={'schemaVersion':'policy-registry/v1','name':b['sp06']['policyName'],'modules':[{'id':id,'content':(Path('policies')/id).read_text()}for id in ['tool/v1/tool.rego','action/v1/action.rego']]}
with m.API()as api:
 tenant=api.session()['tenantId'];name=content['name'];kind='policy'
 draft=api.write('registry-policy-draft.json','registry_administration','POST','/api/v1/admin/registry-drafts',{'kind':kind,'logicalName':name,'content':content})
 payload={'domain':'ops-config-registry/v1','tenantId':tenant,'kind':kind,'logicalName':name,'schemaId':'https://ops.local/schemas/'+content['schemaVersion'],'digest':'sha256:'+hashlib.sha256(canonical(content)).hexdigest()}
 published=api.write('registry-policy-publication.json','registry_administration','POST','/api/v1/admin/registry-drafts/'+draft['draftId']+':publish',{'expectedRevision':draft['revision'],'signature':base64.b64encode(key.sign(canonical(payload))).decode(),'signerKeyId':'owned-acceptance'})
 api.write('registry-policy-activation.json','registry_administration','POST','/api/v1/admin/registry-activations',{'kind':kind,'logicalName':name,'versionId':published['versionId'],'scopeType':'tenant','expectedRevision':0},200)
print('Signed read-only policy published and activated.')
