# Adapted operator-only acceptance driver; private inputs and explicit owned context.
import os
os.environ['KUBECONFIG']='/Users/mssc/.local/share/ops-platform/acceptance-20261130-5h/kubeconfig'
from pathlib import Path
import base64,json,os,subprocess,time,socket,ssl,http.client,sys
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.hazmat.primitives.serialization import Encoding,PrivateFormat,PublicFormat,NoEncryption
os.umask(0o077);r=Path('/Users/mssc/Documents/Code/ops/platform/artifacts/current-release/project-advance-20261129');p=Path('/Users/mssc/.local/share/ops-platform/acceptance-20261130-5h');host='ops-openbao.ops-system.svc.cluster.local'
pf=subprocess.Popen(['kubectl','--context','kind-ops-acceptance-20261130','-n','ops-system','port-forward','svc/ops-openbao','28200:8200'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
try:
 for _ in range(100):
  try:s=socket.create_connection(('127.0.0.1',28200),1);s.close();break
  except OSError:time.sleep(.2)
 context=ssl.create_default_context(cafile=str(p/'openbao-ca.pem'));token=json.loads((p/'openbao-recovery.json').read_text())['rootToken']
 def request(method,path,body=None):
  c=http.client.HTTPSConnection(host,8200,context=context,timeout=20);c.sock=context.wrap_socket(socket.create_connection(('127.0.0.1',28200),5),server_hostname=host)
  c.request(method,path,body=json.dumps(body)if body is not None else None,headers={'X-Vault-Token':token,'Content-Type':'application/json'});response=c.getresponse();raw=response.read();status=response.status;c.close();assert status in (200,204),f'Fixed OpenBao endpoint rejected request: {status}';return raw
 request('POST','/v1/transit/keys/ops-native-mfa',{'type':'aes256-gcm96','exportable':False,'allow_plaintext_backup':False})
 ca=request('GET','/v1/pki/ca/pem');assert b'BEGIN CERTIFICATE'in ca and b'PRIVATE KEY'not in ca
 (p/'workload-ca.pem').write_bytes(ca)
finally:pf.terminate();pf.wait(timeout=10)
with (Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/project-continuation-20261129/final-recovery/openbao-native-mfa.json')).open('w')as f:subprocess.run([str(r/'opsctl-host'),'openbao','configure','--profile',str(r/'profile-observed.yaml'),'--ca-file',str(p/'openbao-ca.pem'),'--recovery-file',str(p/'openbao-recovery.json'),'--bundle-dir',str(r/'bundle'),'--investigation-signing','--native-mfa-key','ops-native-mfa'],stdout=f,check=True)
key=Ed25519PrivateKey.generate();seed=key.private_bytes(Encoding.Raw,PrivateFormat.Raw,NoEncryption());pub=key.public_key().public_bytes(Encoding.Raw,PublicFormat.Raw)
(p/'context.key').write_bytes(seed+pub);(p/'context.pub').write_bytes(pub)
b=json.loads((r/'business-values.json').read_text());bootstrap=json.loads((Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/project-continuation-20261129/final-recovery/install-bootstrap.json')).read_text())
secrets={b['sp04']['apiIdentitySecret']:{'ca.pem':ca,'context.key':seed+pub},b['sp04']['workerIdentitySecret']:{'ca.pem':ca,'context.pub':pub},b['sp06']['identitySecret']:{'ca.pem':ca},b['sp08']['tlsSecretName']:{k:v.encode()for k,v in json.loads((p/'web-tls.json').read_text()).items()},'ops-platform-runtime':{k:v.encode()for k,v in json.loads((p/'runtime-secret.json').read_text()).items()}}
for name,data in secrets.items():
 secret={'apiVersion':'v1','kind':'Secret','metadata':{'name':name,'namespace':'ops-system','labels':{'ops.platform.io/managed-by':'opsctl-bootstrap','ops.platform.io/installation-id':bootstrap['installationId']}},'type':'Opaque','data':{k:base64.b64encode(v).decode()for k,v in data.items()}}
 result=subprocess.run(['kubectl','--context','kind-ops-acceptance-20261130','create','-f','-'],input=json.dumps(secret),text=True,capture_output=True);assert result.returncode==0,'Secret creation rejected for '+name
(Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/project-continuation-20261129/final-recovery/business-secret-keys.json')).write_text(json.dumps({k:sorted(v)for k,v in secrets.items()},indent=2)+'\n')
admin=json.loads((p/'archive-iam-input.json').read_text())['bootstrapAdmin'];(p/'archive-bootstrap-private.json').write_text(json.dumps(admin))
subprocess.run([sys.executable,str(Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/project-continuation-20261129/final-recovery/check-empty-archive.py'))],check=True)
with(Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/project-continuation-20261129/final-recovery/archive-bucket.json')).open('w')as f:subprocess.run([str(r/'opsctl-host'),'bootstrap','archive-bucket','--profile',str(r/'profile-resolved.yaml'),'--secrets-file',str(p/'archive-bootstrap-private.json')],stdout=f,check=True)
with(Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/project-continuation-20261129/final-recovery/graph-leases.json')).open('w')as f:subprocess.run([str(r/'opsctl-host'),'bootstrap','graph-leases','--profile',str(r/'profile-resolved.yaml'),'--business-values',str(r/'business-values.json')],stdout=f,check=True)
print('Private workload identity, native MFA key, archive and graph leases initialized.')
