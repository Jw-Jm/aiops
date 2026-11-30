import os
os.environ['KUBECONFIG']='/Users/mssc/.local/share/ops-platform/acceptance-20261130-final/kubeconfig'
from pathlib import Path
import json,subprocess,socket,ssl,http.client,base64,time,urllib.parse
private=Path('/Users/mssc/.local/share/ops-platform/acceptance-20261130-final')
class Sources:
 def __enter__(self):
  self.pfs=[];self.creds={c['name']:c for c in json.loads((private/'victoria-private.json').read_text())['sources']}
  for name,port,local in [('victoriametrics',8428,28428),('victorialogs',9428,29428)]:
   service='ops-victoria-metrics'if port==8428 else'ops-victoria-logs';p=subprocess.Popen(['kubectl','--context','kind-ops-qualification-20261130','-n','ops-system','port-forward','svc/'+service,f'{local}:{port}'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL);self.pfs.append(p)
   for _ in range(100):
    try:s=socket.create_connection(('127.0.0.1',local),1);s.close();break
    except OSError:time.sleep(.2)
  return self
 def __exit__(self,*_):
  for p in self.pfs:p.terminate();p.wait(timeout=10)
 def get(self,name,path,auth=True):
  port,local,service=(8428,28428,'ops-victoria-metrics')if name=='victoriametrics'else(9428,29428,'ops-victoria-logs');cred=self.creds[name];host=service+'.ops-system.svc.cluster.local';ctx=ssl.create_default_context(cadata=cred['ca']);c=http.client.HTTPSConnection(host,port,context=ctx,timeout=20);c.sock=ctx.wrap_socket(socket.create_connection(('127.0.0.1',local),5),server_hostname=host);headers={}
  if auth:headers['Authorization']='Basic '+base64.b64encode((cred['username']+':'+cred['password']).encode()).decode()
  c.request('GET',path,headers=headers);r=c.getresponse();status=r.status;body=r.read();c.close();return status,body
 def metrics(self,query):
  status,raw=self.get('victoriametrics','/api/v1/query?'+urllib.parse.urlencode(dict(query=query,nocache=1)));assert status==200;return json.loads(raw)['data']['result']
 def logs(self,query):
  status,raw=self.get('victorialogs','/select/logsql/query?'+urllib.parse.urlencode(dict(query=query)));assert status==200;return [json.loads(l)for l in raw.splitlines()if l]
