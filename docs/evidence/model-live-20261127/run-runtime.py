"""Disposable ARM64 DB/Bao plus the native investigator; no production changes."""
import argparse,json,os,secrets,ssl,subprocess,tempfile,time,urllib.request
from pathlib import Path
parser=argparse.ArgumentParser();parser.add_argument('--read-closure',action='store_true');parser.add_argument('--fault-evidence',action='store_true');parser.add_argument('--history-integrity',action='store_true');parser.add_argument('--output',type=Path);parser.add_argument('--binary',type=Path);parser.add_argument('--python-source',type=Path);args=parser.parse_args()
root=Path.cwd();out=(args.output or root/('docs/evidence/investigation-read-closure-20261127' if args.read_closure else 'docs/evidence/model-live-20261127')).resolve();out.mkdir(parents=True,exist_ok=True);owned=[]
assert not (out/'observations.jsonl').exists(),'Archive prior observations before a new paid run'
private=Path(tempfile.mkdtemp(prefix='ops-model-live-'));os.chmod(private,0o700)
config=json.loads((Path.home()/'.config/ops/credentials/deepseek-acceptance.json').read_text());key=config['apiKey']
password=secrets.token_hex(20);token=secrets.token_hex(20)
def run(args,**kwargs):return subprocess.run(args,check=True,stdout=subprocess.PIPE,stderr=subprocess.PIPE,**kwargs)
def start(name,args):
 run(['docker','run','-d','--pull=never','--name',name,'--label','ops.platform.test=model-live-20261127',*args]);owned.append(name)
 return int(run(['docker','port',name,'5432/tcp' if 'postgres' in name else ('8428/tcp' if 'metrics' in name else ('9428/tcp' if 'logs' in name else '8200/tcp'))]).stdout.decode().strip().rsplit(':',1)[1])
report={'architecture':'arm64','productionModified':False,'externalModel':True,'syntheticBusinessFixtures':True,'privateProviderErrorsExported':False}
try:
 pg=start('ops-model-live-postgres',['--tmpfs','/var/lib/postgresql/data:rw','-e','POSTGRES_PASSWORD='+password,'-p','127.0.0.1::5432','sha256:75731e2765e7d0c8bb7dea960ef3bdcde68d16314991ab2057a2a74ea0fff257'])
 bao=start('ops-model-live-bao',['--user','0','--tmpfs','/tmp/bao-certs:rw,mode=0700','-e','BAO_DEV_ROOT_TOKEN_ID='+token,'-p','127.0.0.1::8200','--entrypoint','bao','sha256:4ca9310dd2a50c746d4227f44058088ee0470a8470031ee3f09cc8b1a69dd7f6','server','-dev','-dev-tls','-dev-tls-cert-dir=/tmp/bao-certs','-dev-listen-address=0.0.0.0:8200','-dev-no-store-token'])
 for _ in range(60):
  result=subprocess.run(['docker','exec','ops-model-live-bao','cat','/tmp/bao-certs/vault-ca.pem'],capture_output=True)
  if result.returncode==0 and result.stdout.startswith(b'-----BEGIN CERTIFICATE-----'):(private/'vault-ca.pem').write_bytes(result.stdout)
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
 if args.python_source:env['OPS_ASSISTANT_TEST_PYTHON_SOURCE']=str(args.python_source.resolve())
 if args.read_closure or args.fault_evidence or args.history_integrity:
  metrics=start('ops-model-live-metrics',['-p','127.0.0.1:'+('18428' if args.fault_evidence else '')+':8428','sha256:b10c78f4bd9b52554b7f863ff416e480d931b1811f591049d166eea1fb247638'])
  logs_port=start('ops-model-live-logs',['-p','127.0.0.1:'+('19428' if args.fault_evidence else '')+':9428','sha256:47b820890d64c4575a2a0a46415dcd8a4fd59a0f1fcd6a377693d7aea639442e'])
  env.update(OPS_ASSISTANT_READ_CLOSURE='1',OPS_ASSISTANT_READ_ORBSTACK='1',OPS_ASSISTANT_TEST_METRICS_URL=f'http://127.0.0.1:{metrics}',OPS_ASSISTANT_TEST_LOGS_URL=f'http://127.0.0.1:{logs_port}')
 if args.fault_evidence:
  env['OPS_ASSISTANT_FIVE_KUBECONFIG']=os.environ.get('KUBECONFIG','')
  owner=json.loads(Path('/tmp/ops-quality-live-owner.json').read_text());env['KUBECONFIG']=str(Path(owner['directory'])/'kubeconfig')
  env['OPS_ASSISTANT_RUNTIME_ACCEPTANCE']='1';env['OPS_ASSISTANT_READ_CLOSURE']='0';env['OPS_ASSISTANT_FAULT_EVIDENCE']='1'
  env['OPS_ASSISTANT_LIVE_SOURCE_DIR']=str(out/'live-source')
  prepare=subprocess.run(['python3','scripts/assistant-runtime/prepare_quality_fault.py','--output',str(out)],env=env,capture_output=True,text=True)
  (out/'fault-setup.log').write_text(prepare.stdout+prepare.stderr)
  assert prepare.returncode==0,'Owned actual fault preparation failed'
  if not (out/'live-source/receipt.json').exists():
   collect=subprocess.run(['python3','scripts/assistant-runtime/collect_live.py','--namespace','ops-assistant-live-20261127','--output',str(out/'live-source'),'--seconds','370'],env=env,capture_output=True,text=True)
   (out/'collection.log').write_text(collect.stdout+collect.stderr)
   assert collect.returncode==0,'Actual fault collection had gaps; cannot qualify it'
  else:
   metric_lines=[];log_lines=[]
   for line in (out/'live-source/observations.jsonl').read_text().splitlines():
    row=json.loads(line)
    if row['type'] in ('cadvisor','kubernetes','node'):
     metric_lines.append(row['metric']+'{'+','.join(k+'='+json.dumps(v) for k,v in row['labels'].items())+'} '+str(row['value'])+' '+str(row['timestampMs']))
    elif row['type']=='log':log_lines.append(json.dumps(row['row']))
   for address,path,body,mime in [('http://127.0.0.1:18428','/api/v1/import/prometheus','\n'.join(metric_lines)+'\n','text/plain'),('http://127.0.0.1:19428','/insert/jsonline?_stream_fields=tenant,cluster,namespace,uid','\n'.join(log_lines)+'\n','application/stream+json')]:
    request=urllib.request.Request(address+path,data=body.encode(),headers={'Content-Type':mime},method='POST')
    with urllib.request.urlopen(request,timeout=10) as reply:assert reply.status in (200,204)
   report['replayedActualCollection']=True
 if args.history_integrity:env['OPS_ASSISTANT_HISTORY_INTEGRITY']='1'
 # Logs are private until all known credentials have been removed.
 tests='^(TestAssistantActualFaultEvidence|TestAssistantChineseEvaluation)$' if args.fault_evidence else '^(TestAssistantRealModelMCP|TestAssistantChineseEvaluation)$'
 command=[str(args.binary.resolve()),'-test.run',tests,'-test.count=1','-test.timeout=25m','-test.v'] if args.binary else ['go','test','./test/integration','-run',tests,'-count=1','-timeout=25m','-v']
 with (private/'runtime.log').open('w') as log:result=subprocess.run(command,cwd=root/'test/integration' if args.binary else root,env=env,stdout=log,stderr=subprocess.STDOUT)
 raw=(private/'runtime.log').read_text(errors='replace')
 for secret in [key,password,token]:raw=raw.replace(secret,'[redacted]')
 (out/'runtime.log').write_text(raw);report['integrationExitCode']=result.returncode

except Exception as error:
 report['setupError']=type(error).__name__;report['setupStageMessage']=str(error) if isinstance(error,AssertionError) else 'See private diagnostics';report['integrationExitCode']=1
 if 'ops-model-live-bao' in owned:
  logs=subprocess.run(['docker','logs','ops-model-live-bao'],capture_output=True,text=True);(private/'bao-setup.log').write_text(logs.stdout+logs.stderr)
finally:
 if args.fault_evidence and Path('/tmp/ops-quality-live-owner.json').exists():
  owner=json.loads(Path('/tmp/ops-quality-live-owner.json').read_text());worker=owner['name']+'-worker'
  result=subprocess.run(['docker','inspect',worker],capture_output=True,text=True)
  if result.returncode==0 and json.loads(result.stdout)[0]['Config']['Labels'].get('io.x-k8s.kind.cluster')==owner['name']:
   subprocess.run(['docker','unpause',worker],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
 if (private/'model.key').exists():(private/'model.key').unlink()
 for name in owned:subprocess.run(['docker','rm','-f',name],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True)
 report['ownedContainersRemoved']=True
 # Private provider diagnostics remain outside the repository for failed calls.
 report['privateDiagnosticsDirectory']=str(private)
 (out/'runtime.json').write_text(json.dumps(report,ensure_ascii=False,indent=2)+'\n')
print(json.dumps(report));raise SystemExit(report['integrationExitCode'])
