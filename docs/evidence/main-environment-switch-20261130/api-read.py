# Adapted operator-only acceptance driver; private inputs and explicit owned context.
import os
os.environ['KUBECONFIG']='/Users/mssc/.local/share/ops-platform/current-release-20261130/kubeconfig'
from pathlib import Path
import os,json,http.client,http.cookies,subprocess,socket,time,secrets,uuid,base64,hmac,hashlib,struct,urllib.parse
os.umask(0o077)
r=Path('/Users/mssc/Documents/Code/ops/platform/artifacts/current-release/main-switch-20261130');p=Path('/Users/mssc/.local/share/ops-platform/current-release-20261130');origin='https://192.168.139.2:30443'
class API:
 def __init__(self):
  self.cookie=(p/'acceptance-read-session').read_text()if(p/'acceptance-read-session').exists()else'';self.csrf='';self.pf=None
 def __enter__(self):
  self.pf=subprocess.Popen(['kubectl','--context','orbstack','-n','ops-system','port-forward','svc/ops-api','28082:8080'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
  for _ in range(100):
   try:s=socket.create_connection(('127.0.0.1',28082),1);s.close();break
   except OSError:time.sleep(.2)
  return self
 def __exit__(self,*_):self.pf.terminate();self.pf.wait(timeout=10)
 def call(self,method,path,body=None,expected=200,headers=None):
  h={'Origin':origin,'Sec-Fetch-Site':'same-origin','X-Tenant-ID':json.loads((r/'business-values.json').read_text())['humanAuth']['tenantId']}
  if self.cookie:h['Cookie']='__Host-ops-session='+self.cookie
  if method!='GET':h.update({'Content-Type':'application/json','X-CSRF-Token':self.csrf,'Idempotency-Key':str(uuid.uuid4())})
  h.update(headers or {});c=http.client.HTTPConnection('127.0.0.1',28082,timeout=30);c.request(method,path,body=json.dumps(body,ensure_ascii=False,separators=(',',':')).encode()if body is not None else None,headers=h);response=c.getresponse();raw=response.read();status=response.status
  cookie=response.getheader('Set-Cookie')
  if cookie:
   jar=http.cookies.SimpleCookie();jar.load(cookie)
   if '__Host-ops-session'in jar:self.cookie=jar['__Host-ops-session'].value;(p/'acceptance-read-session').write_text(self.cookie)
  c.close();data=json.loads(raw)
  assert status in (expected if isinstance(expected, tuple) else (expected,)),f'{method} {path}: {status} {data.get("code",data.get("message","request rejected"))}'
  if isinstance(data.get('data'),dict) and 'csrf'in data['data']:self.csrf=data['data']['csrf']['token']
  return data
 def session(self):return self.call('GET','/api/v1/auth/session')['data']
 def login(self,password):return self.call('POST','/api/v1/auth/login',{'loginName':'ops-admin','password':password,'deviceLabel':'ARM64 installation acceptance'},expected=201)['data']
 def totp(self):
  secret=json.loads((p/'administrator-mfa.json').read_text())['secret'];b=base64.b32decode(secret+'='*((8-len(secret)%8)%8));d=hmac.digest(b,struct.pack('>Q',int(time.time()//30)),'sha1');return str((int.from_bytes(d[d[-1]&15:][:4],'big')&0x7fffffff)%1000000).zfill(6)
 def challenge(self,operation,target,wait=True):
  if wait:time.sleep(30-time.time()%30+.2)
  session=self.session();c=self.call('POST','/api/v1/auth/step-up-challenges',{'operation':operation,'target':target,'expectedSessionVersion':session['revocation']['sessionVersion']},201)['data'];id=c['challengeId'];rev=c['revision']
  password=(p/'administrator-password').read_text()
  for method,credential in [('password',password),('totp',self.totp())]:
   v=self.call('POST',f'/api/v1/auth/step-up-challenges/{id}:verify',{'method':method,'credential':credential,'expectedChallengeRevision':rev})['data'];rev=v['revision']
  assert v['verified']is True,'MFA challenge incomplete'
  return id,session
 def write(self,name,operation,method,path,body,expected=201):
  report=Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/main-environment-switch-20261130')/name
  if report.exists():return json.loads(report.read_text())['data']
  self.session();bound=dict(body)
  if method=='POST' and (path=='/api/v1/admin/users' or path.startswith('/api/v1/admin/users/') and path.endswith('/password:reset')) and 'initialPassword'in bound:
   bound['initialPassword']='hmac-sha256:'+hmac.new(self.csrf.encode(),bound['initialPassword'].encode(),hashlib.sha256).hexdigest()
  digest='sha256:'+hashlib.sha256(json.dumps(bound,sort_keys=True,ensure_ascii=False,separators=(',',':')).encode()).hexdigest();id,_=self.challenge(operation,{'kind':'administrative_write','write':{'method':method,'path':path,'bodyDigest':digest}})
  result=self.call(method,path,body,expected,{'X-Ops-Step-Up-Challenge':id});report.write_text(json.dumps(result,indent=2,ensure_ascii=False)+'\n');return result['data']
if __name__=='__main__':
 with API()as api:
  if not(p/'administrator-password').exists():
   initial=(p/'administrator-initial-password').read_text();s=api.login(initial);password=secrets.token_urlsafe(36);(p/'administrator-password').write_text(password)
   api.call('POST','/api/v1/auth/password:change',{'currentPassword':initial,'newPassword':password,'expectedCredentialVersion':s['revocation']['credentialVersion']},201)
  s=api.session()
  if not(p/'administrator-mfa.json').exists():
   e=api.call('POST','/api/v1/auth/mfa/enrollments',{'method':'totp','expectedCredentialVersion':s['revocation']['credentialVersion']},201)['data'];secret=urllib.parse.parse_qs(urllib.parse.urlparse(e['otpauthUri']).query)['secret'][0];(p/'administrator-mfa.json').write_text(json.dumps({'secret':secret,'enrollmentId':e['enrollmentId']}))
   id,s=api.challenge('mfa_enrollment',{'kind':'mfa_enrollment','enrollmentId':e['enrollmentId'],'revision':1},wait=False)
   time.sleep(30-time.time()%30+.2)
   result=api.call('POST',f'/api/v1/auth/mfa/enrollments/{e["enrollmentId"]}:verify',{'totpCode':api.totp(),'expectedEnrollmentRevision':1,'stepUp':{'challengeId':id,'sessionRef':s['sessionRef']}})
   (p/'administrator-mfa-recovery.json').write_text(json.dumps(result))
  (Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/main-environment-switch-20261130/native-authentication.json')).write_text(json.dumps({'passwordRotated':True,'nativeSessionIssued':True,'mfaEnrolled':True,'privateCredentialsOutsideRepository':True,'tenantId':s['tenantId']},indent=2)+'\n')
 print('Native administrator password rotated and MFA enrolled through formal APIs.')
