from pathlib import Path
import json,socket,subprocess,time,hashlib,datetime
import boto3
from botocore.config import Config
w=Path.cwd()/'artifacts/current-release/license-acceptance';e=w/'evidence';p=Path.home()/'.local/share/ops-platform/current-release-20261124';host='ops-seaweedfs-s3.ops-system.svc.cluster.local';pf=subprocess.Popen(['kubectl','--context','orbstack','-n','ops-system','port-forward','svc/ops-seaweedfs-s3','18333:8333'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL);original=socket.getaddrinfo
try:
 for _ in range(100):
  try:s=socket.create_connection(('127.0.0.1',18333),1);s.close();break
  except OSError:time.sleep(.2)
 socket.getaddrinfo=lambda name,*args,**kwargs:original('127.0.0.1'if name==host else name,*args,**kwargs)
 c=json.loads((p/'archive-bootstrap-private.json').read_text());client=boto3.client('s3',endpoint_url='https://'+host+':18333',aws_access_key_id=c['accessKey'],aws_secret_access_key=c['secretKey'],region_name='us-east-1',verify=str(p/'archive-ca.pem'),config=Config(proxies={},s3={'addressing_style':'path'},retries={'max_attempts':1},connect_timeout=5,read_timeout=20));results=[]
 for fact in json.loads((e/'fault-archive-read.json').read_text())['facts']:
  ref=fact['archiveRef'];obj=ref['object'];args=dict(Bucket='ops-current-archive',Key=obj['key'],VersionId=obj['versionId']);raw=client.get_object(**args)['Body'].read();digest='sha256:'+hashlib.sha256(raw).hexdigest();assert digest==obj['digest']==ref['ciphertextDigest'] and len(raw)==obj['size'];retention=client.get_object_retention(**args)['Retention'];assert retention['Mode']=='COMPLIANCE';expected=datetime.datetime.fromisoformat(obj['retainUntil'].replace('Z','+00:00'));assert retention['RetainUntilDate']>=expected
  results.append(dict(evidenceId=fact['evidenceId'],objectVersionId=obj['versionId'],ciphertextDigest=digest,size=len(raw),mode=retention['Mode'],retainUntil=retention['RetainUntilDate'].isoformat(),platformReplayState=fact['replayState']))
 (e/'fault-exact-object-retention.json').write_text(json.dumps(dict(status='passed',tlsVerified=True,exactVersionAndDigestVerified=True,objects=results),indent=2)+'\n');print('Exact supporting evidence version, digest and COMPLIANCE retention verified.')
finally:socket.getaddrinfo=original;pf.terminate();pf.wait(timeout=10)
