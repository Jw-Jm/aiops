"""Disposable ARM64 DB/Bao plus the native investigator; no production changes."""
import json,os,secrets,ssl,subprocess,tempfile,time,urllib.request
from pathlib import Path
root=Path.cwd();out=root/'docs/evidence/model-live-20261127';owned=[]
private=Path(tempfile.mkdtemp(prefix='ops-model-live-'));os.chmod(private,0o700)
config=json.loads((Path.home()/'.config/ops/credentials/deepseek-acceptance.json').read_text());key=config['apiKey']
password=secrets.token_hex(20);token=secrets.token_hex(20)
def run(args,**kwargs):return subprocess.run(args,check=True,stdout=subprocess.PIPE,stderr=subprocess.PIPE,**kwargs)
def start(name,args):
 run(['docker','run','-d','--pull=never','--name',name,'--label','ops.platform.test=model-live-20261127',*args]);owned.append(name)
 return int(run(['docker','port',name,'5432/tcp' if 'postgres' in name else '8200/tcp']).stdout.decode().strip().rsplit(':',1)[1])
report={'architecture':'arm64','productionModified':False,'externalModel':True,'syntheticBusinessFixtures':True,'privateProviderErrorsExported':False}
try:
 pg=start('ops-model-live-postgres',['--tmpfs','/var/lib/postgresql/data:rw','-e','POSTGRES_PASSWORD='+password,'-p','127.0.0.1::5432','sha256:75731e2765e7d0c8bb7dea960ef3bdcde68d16314991ab2057a2a74ea0fff257'])
 bao=start('ops-model-live-bao',['--tmpfs','/tmp/bao-certs:rw,mode=0700','-e','BAO_DEV_ROOT_TOKEN_ID='+token,'-p','127.0.0.1::8200','--entrypoint','bao','sha256:4ca9310dd2a50c746d4227f44058088ee0470a8470031ee3f09cc8b1a69dd7f6','server','-dev','-dev-tls','-dev-tls-cert-dir=/tmp/bao-certs','-dev-listen-address=0.0.0.0:8200','-dev-no-store-token'])
 for _ in range(60):
  result=subprocess.run(['docker','cp','ops-model-live-bao:/tmp/bao-certs/.',str(private)],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
  if result.returncode==0 and list(private.glob('*ca.pem')):break
  time.sleep(.5)
 ca_candidates=list(private.glob('*ca.pem'))
 assert ca_candidates,'Disposable Bao TLS CA unavailable'
 ca_file=ca_candidates[0]
 ctx=ssl.create_default_context(cafile=str(ca_file))
 for _ in range(60):
  try:
   with urllib.request.urlopen('https://127.0.0.1:'+str(bao)+'/v1/sys/health',context=ctx,timeout=2) as response:assert response.status==200
   if subprocess.run(['docker','exec','ops-model-live-postgres','pg_isready','-U','postgres'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL).returncode==0:break
  except Exception:pass
  time.sleep(.5)
 keyfile=private/'model.key';keyfile.write_text(key);os.chmod(keyfile,0o600)
 env={**os.environ,'SP03_TEST_DATABASE_URL':f'postgres://postgres:{password}@127.0.0.1:{pg}/postgres?sslmode=disable','SP03_TEST_OPENBAO_URL':f'https://127.0.0.1:{bao}','SP03_TEST_OPENBAO_CA_FILE':str(ca_file),'SP03_TEST_OPENBAO_TOKEN':token,'OPS_ASSISTANT_REAL_MODEL':'1','OPS_ASSISTANT_TEST_PYTHON_EXECUTABLE':str(root/'services/investigator/.venv/bin/python'),'OPS_ASSISTANT_TEST_PYTHON_SOURCE':str(root/'services/investigator/src'),'OPS_ASSISTANT_DEEPSEEK_KEY_FILE':str(keyfile),'OPS_ASSISTANT_EVALUATION':'1','OPS_ASSISTANT_EVALUATION_OUTPUT':str(out/'observations.jsonl')}
 # Logs are private until all known credentials have been removed.
 with (private/'runtime.log').open('w') as log:result=subprocess.run(['go','test','./test/integration','-run','^(TestAssistantRealModelMCP|TestAssistantChineseEvaluation)$','-count=1','-timeout=25m','-v'],env=env,stdout=log,stderr=subprocess.STDOUT)
 raw=(private/'runtime.log').read_text(errors='replace')
 for secret in [key,password,token]:raw=raw.replace(secret,'[redacted]')
 (out/'runtime.log').write_text(raw);report['integrationExitCode']=result.returncode
except Exception as error:
 report['setupError']=type(error).__name__;report['setupStageMessage']=str(error) if isinstance(error,AssertionError) else 'See private diagnostics';report['integrationExitCode']=1
 if 'ops-model-live-bao' in owned:
  logs=subprocess.run(['docker','logs','ops-model-live-bao'],capture_output=True,text=True);(private/'bao-setup.log').write_text(logs.stdout+logs.stderr)
finally:
 for name in owned:subprocess.run(['docker','rm','-f',name],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True)
 report['ownedContainersRemoved']=True
 # Private provider diagnostics remain outside the repository for failed calls.
 report['privateDiagnosticsDirectory']=str(private)
 (out/'runtime.json').write_text(json.dumps(report,ensure_ascii=False,indent=2)+'\n')
print(json.dumps(report));raise SystemExit(report['integrationExitCode'])
