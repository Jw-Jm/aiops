# Adapted operator-only acceptance driver; private inputs and explicit owned context.
import os
os.environ['KUBECONFIG']='/Users/mssc/.local/share/ops-platform/acceptance-20261130-5h/kubeconfig'
from pathlib import Path
import json,socket,subprocess,time
import boto3
from botocore.config import Config
r=Path('/Users/mssc/Documents/Code/ops/platform/artifacts/current-release/project-advance-20261129');p=Path('/Users/mssc/.local/share/ops-platform/acceptance-20261130-5h');host='ops-seaweedfs-s3.ops-system.svc.cluster.local';pf=subprocess.Popen(['kubectl','--context','kind-ops-acceptance-20261130','-n','ops-system','port-forward','svc/ops-seaweedfs-s3','28333:8333'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL);original=socket.getaddrinfo
try:
 for _ in range(100):
  try:s=socket.create_connection(('127.0.0.1',28333),1);s.close();break
  except OSError:time.sleep(.2)
 def resolve(name,*args,**kwargs):return original('127.0.0.1'if name==host else name,*args,**kwargs)
 socket.getaddrinfo=resolve;c=json.loads((p/'archive-bootstrap-private.json').read_text());client=boto3.client('s3',endpoint_url='https://'+host+':28333',aws_access_key_id=c['accessKey'],aws_secret_access_key=c['secretKey'],region_name='us-east-1',verify=str(p/'archive-ca.pem'),config=Config(proxies={},s3={'addressing_style':'path'},connect_timeout=5,read_timeout=20));buckets=client.list_buckets().get('Buckets',[]);assert not buckets,'Archive backend is not empty';(Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/project-continuation-20261129/final-recovery/archive-before-initialization.json')).write_text(json.dumps({'status':'passed','bucketCountBeforeInitialization':0,'TLSVerified':True,'oldArchiveNotReused':True},indent=2)+'\n');print('Fresh archive backend has no previous buckets or objects.')
finally:socket.getaddrinfo=original;pf.terminate();pf.wait(timeout=10)
