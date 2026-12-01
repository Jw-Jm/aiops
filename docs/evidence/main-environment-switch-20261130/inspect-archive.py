#!/usr/bin/env python3
"""Read retention before considering any fresh-install cleanup."""
import datetime,json,os,socket,subprocess,time
from pathlib import Path
import boto3
from botocore.config import Config
E=Path(__file__).resolve().parent
P=Path.home()/'.local/share/ops-platform/current-release-20261124'
assert json.loads((E/'main-before.json').read_text())['clusterUID']=='b6fb49c6-61eb-450f-a1c4-a794958b5c62'
HOST='ops-seaweedfs-s3.ops-system.svc.cluster.local'
pf=subprocess.Popen(['kubectl','--context','orbstack','-n','ops-system','port-forward','svc/ops-seaweedfs-s3','18333:8333'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
original=socket.getaddrinfo
try:
 for _ in range(100):
  try:socket.create_connection(('127.0.0.1',18333),1).close();break
  except OSError:time.sleep(.2)
 socket.getaddrinfo=lambda host,*a,**kw:original('127.0.0.1' if host==HOST else host,*a,**kw)
 secret=json.loads((P/'archive-bootstrap-private.json').read_text())
 client=boto3.client('s3',endpoint_url='https://'+HOST+':18333',aws_access_key_id=secret['accessKey'],aws_secret_access_key=secret['secretKey'],region_name='us-east-1',verify=str(P/'archive-ca.pem'),config=Config(proxies={},s3={'addressing_style':'path'},connect_timeout=5,read_timeout=20))
 bucket='ops-current-archive';lock=client.get_object_lock_configuration(Bucket=bucket)['ObjectLockConfiguration'];versions=[];markers=[]
 for page in client.get_paginator('list_object_versions').paginate(Bucket=bucket):
  versions.extend(dict(key=x['Key'],versionId=x['VersionId'],size=x['Size'],lastModified=x['LastModified'].isoformat()) for x in page.get('Versions',[]));markers.extend(dict(key=x['Key'],versionId=x['VersionId']) for x in page.get('DeleteMarkers',[]))
 samples=[]
 for item in versions[:3]:
  retention=client.get_object_retention(Bucket=bucket,Key=item['key'],VersionId=item['versionId'])['Retention'];samples.append(dict(**item,mode=retention['Mode'],retainUntil=retention['RetainUntilDate'].isoformat()))
 now=datetime.datetime.now(datetime.timezone.utc)
 out=dict(status='inspected',at=now.isoformat(),bucket=bucket,objectLock=lock,objectVersions=len(versions),deleteMarkers=len(markers),totalCiphertextBytes=sum(x['size'] for x in versions),samples=samples,protectedSampleCount=sum(x['mode']=='COMPLIANCE' and datetime.datetime.fromisoformat(x['retainUntil'])>now for x in samples),tlsVerified=True,mutations=0)
 (E/'archive-before.json').write_text(json.dumps(out,indent=2)+'\n');print(json.dumps(out,indent=2))
finally:
 socket.getaddrinfo=original;pf.terminate();pf.wait(timeout=10)
