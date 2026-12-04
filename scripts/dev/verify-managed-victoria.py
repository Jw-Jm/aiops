#!/usr/bin/env python3
"""Owned TLS Victoria canaries; secrets remain outside the repository."""
import argparse,base64,json,os,secrets,shutil,ssl,subprocess,tempfile,time,urllib.request,uuid
from pathlib import Path
p=argparse.ArgumentParser();p.add_argument('--private-dir',required=True);p.add_argument('--evidence-dir',required=True);a=p.parse_args()
root=Path(__file__).resolve().parents[2];private=Path(a.private_dir).expanduser().resolve();out=Path(a.evidence_dir).resolve();out.mkdir(parents=True,exist_ok=False)
work=Path(tempfile.mkdtemp(prefix='victoria-owned-',dir=private));work.chmod(0o700);owner='victoria-'+uuid.uuid4().hex[:10];containers=[];report={'status':'failed','mainModified':False,'canaryBoundary':'Actual backends with deliberately injected tenant-scoped observations; not production metrics/logs','images':{},'containersRemoved':False}
def run(args):
 r=subprocess.run(args,stdout=subprocess.PIPE,stderr=subprocess.PIPE);assert r.returncode==0,'command failed; private details suppressed: '+args[0];return r.stdout
try:
 password=secrets.token_urlsafe(32);(work/'password').write_text(password);(work/'password').chmod(0o600)
 run(['openssl','req','-x509','-newkey','rsa:2048','-nodes','-keyout',str(work/'tls.key'),'-out',str(work/'tls.crt'),'-days','1','-subj','/CN=localhost','-addext','subjectAltName=DNS:localhost,IP:127.0.0.1','-addext','basicConstraints=critical,CA:TRUE']);(work/'tls.key').chmod(0o600)
 env=os.environ.copy();env.update(OPS_MANAGED_VICTORIA_LIVE='1',OPS_MANAGED_VICTORIA_CA=str(work/'tls.crt'),OPS_MANAGED_VICTORIA_PASSWORD=password)
 podlist=json.loads(run(['kubectl','--context','orbstack','get','pods','-n','kube-system','-o','json']))['items'];pod=next(x for x in podlist if x['metadata'].get('deletionTimestamp') is None and x.get('status',{}).get('phase')=='Running')
 env['OPS_MANAGED_VICTORIA_UID']=pod['metadata']['uid'];env['OPS_MANAGED_VICTORIA_NAMESPACE']=pod['metadata']['namespace'];env['OPS_MANAGED_VICTORIA_CLUSTER']=run(['kubectl','--context','orbstack','get','namespace','kube-system','-o','jsonpath={.metadata.uid}']).decode()
 report['actualKubernetesIdentity']={'clusterUID':env['OPS_MANAGED_VICTORIA_CLUSTER'],'namespace':env['OPS_MANAGED_VICTORIA_NAMESPACE'],'podUID':env['OPS_MANAGED_VICTORIA_UID'],'podName':pod['metadata']['name']}
 tls=ssl.create_default_context(cafile=str(work/'tls.crt'));header='Basic '+base64.b64encode(('reader:'+password).encode()).decode()
 for kind,short,port,var in [('metrics','b10c78f4bd9b',8428,'OPS_MANAGED_VICTORIA_METRICS_URL'),('logs','47b820890d64',9428,'OPS_MANAGED_VICTORIA_LOGS_URL')]:
  image=run(['docker','image','inspect',short,'--format','{{.Id}}']).decode().strip();report['images'][kind]=image
  cmd=['docker','run','--pull=never','-d','--name',owner+'-'+kind,'--label','ops.platform.test='+owner,'--user',f'{os.getuid()}:{os.getgid()}','--memory','512m','--cpus','1','-p',f'127.0.0.1::{port}','--mount',f'type=bind,source={work},target=/harness,readonly','--tmpfs','/data:rw,nosuid,nodev,size=128m,mode=1777',image,f'-httpListenAddr=:{port}','-storageDataPath=/data/storage','-tls','-tlsCertFile=/harness/tls.crt','-tlsKeyFile=/harness/tls.key','-httpAuth.username=reader','-httpAuth.password=file:///harness/password']
  container=run(cmd).decode().strip();containers.append(container);info=json.loads(run(['docker','inspect',container]))[0];hostport=info['NetworkSettings']['Ports'][str(port)+'/tcp'][0]['HostPort'];endpoint='https://127.0.0.1:'+hostport;env[var]=endpoint
  healthy=False
  for _ in range(80):
   try:
    with urllib.request.urlopen(urllib.request.Request(endpoint+'/health',headers={'Authorization':header}),context=tls,timeout=2) as r:healthy=r.status==200
    if healthy:break
   except Exception:time.sleep(.25)
  assert healthy,'actual '+kind+' backend did not become ready'
 with (out/'runner.log').open('w') as log:
  r=subprocess.run(['python3',str(root/'scripts/dev/verify-managed-source-runtime.py'),'--private-dir',str(private),'--evidence-dir',str(out/'transit-and-backends'),'--victoria-live'],cwd=root,env=env,stdout=log,stderr=subprocess.STDOUT)
 report['exitCode']=r.returncode;assert r.returncode==0,'actual managed backend admission failed; retained evidence'
 report['status']='passed'
finally:
 for c in reversed(containers):
  info=json.loads(run(['docker','inspect',c]))[0];assert info['Id']==c and info['Config']['Labels'].get('ops.platform.test')==owner,'cleanup ownership changed';run(['docker','rm','-f',c])
 report['containersRemoved']=True
 secret_values=[f.read_bytes().strip() for f in work.iterdir() if f.name in ['password','tls.key']]
 leaks=[str(f.relative_to(out)) for f in out.rglob('*') if f.is_file() and any(x and x in f.read_bytes() for x in secret_values)];report['privateMaterialAbsentFromEvidence']=not leaks;assert not leaks,'private material leaked to evidence'
 shutil.rmtree(work);report['privateTemporaryFilesRemoved']=True;(out/'result.json').write_text(json.dumps(report,ensure_ascii=False,indent=2)+'\n')
print(json.dumps({'status':report['status'],'mainModified':False,'ownedCleanup':True}))
