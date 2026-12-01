# Adapted operator-only acceptance driver; private inputs and explicit owned context.
import os
os.environ['KUBECONFIG']='/Users/mssc/.local/share/ops-platform/current-release-20261130/kubeconfig'
from pathlib import Path
import os,json,secrets,subprocess,time,socket,urllib.parse
os.umask(0o077);r=Path('/Users/mssc/Documents/Code/ops/platform/artifacts/current-release/main-switch-20261130');p=Path('/Users/mssc/.local/share/ops-platform/current-release-20261130');e=Path('/Users/mssc/Documents/Code/ops/platform/docs/evidence/main-environment-switch-20261130')
def run(args,report,env=None):
 with(e/report).open('w')as f:
  if Path(args[0]).name=='db-migrate':
   address=subprocess.check_output(['kubectl','--context','orbstack','-n','ops-system','get','pod','ops-postgresql-0','-o','jsonpath={.status.podIP}']).decode()
   parsed=urllib.parse.urlsplit(env['SP03_MIGRATION_DATABASE_URL']);native=urllib.parse.urlunsplit(parsed._replace(netloc=parsed.netloc.rsplit('@',1)[0]+'@'+address+':5432'))
   private_env=p/'native-migration.env';private_env.write_text('SP03_MIGRATION_DATABASE_URL='+native+'\n');private_env.chmod(0o600)
   try:
    target=args[args.index('-to')+1];assert target in ('1','80')
    command=['docker','--context','orbstack','run','--rm','--pull=never','--platform','linux/arm64','--network','host','--read-only','--cap-drop=ALL','--security-opt','no-new-privileges','--user','65532:65532','--env-file',str(private_env),'--mount','type=bind,source='+str(p/'db-migrate')+',target=/tool/db-migrate,readonly','--mount','type=bind,source='+str(p/'installer-source/migrations')+',target=/migrations,readonly','--entrypoint','/tool/db-migrate','sha256:516045e6df7bca87865bb3aa5ab0b6f34bce8cfe7510ff1697ea8cd68443a619','-dir','/migrations','-to',target]
    result=subprocess.run(command,stdout=f,stderr=subprocess.STDOUT)
   finally:private_env.unlink()
  else:result=subprocess.run(args,stdout=f,stderr=subprocess.STDOUT,env=env)
 assert result.returncode==0,'Initialization failed; inspect '+report
pf=subprocess.Popen(['kubectl','--context','orbstack','-n','ops-system','port-forward','svc/ops-postgresql','25432:5432'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
try:
 for _ in range(100):
  try:s=socket.create_connection(('127.0.0.1',25432),1);s.close();break
  except OSError:time.sleep(.2)
 pg=next(s['data']for s in json.loads((p/'dependency-secrets.json').read_text())if s['name']=='ops-postgresql-auth');logins=json.loads((p/'database-logins.json').read_text())
 def dsn(c,host='127.0.0.1:25432',role=None):return 'postgresql://'+urllib.parse.quote(c.get('name',c.get('username')),safe='')+':'+urllib.parse.quote(c['password'],safe='')+'@'+host+'/ops?'+urllib.parse.urlencode({'sslmode':'disable',**({'options':'-c role='+role}if role else{})},quote_via=urllib.parse.quote)
 def query(sql):return subprocess.check_output(['kubectl','--context','orbstack','-n','ops-system','exec','ops-postgresql-0','--','psql','-U','ops_bootstrap','-d','ops','-At','-c',sql]).decode().strip()
 empty=json.loads(query("SELECT json_build_object('userTables',(SELECT count(*) FROM information_schema.tables WHERE table_schema NOT IN ('pg_catalog','information_schema')),'platformSchemaExists',EXISTS(SELECT 1 FROM pg_namespace WHERE nspname='platform'))"));assert empty['userTables']==0 and not empty['platformSchemaExists'];(e/'database-before-initialization.json').write_text(json.dumps(empty,indent=2)+'\n')
 run([str(Path('/Users/mssc/Documents/Code/ops/platform/artifacts/current-release/tools/db-migrate')),'-dir','migrations','-to','1'],'database-migration-1.log',dict(os.environ,SP03_MIGRATION_DATABASE_URL=dsn(pg)))
 run([str(r.parent/'tools/opsctl'),'bootstrap','database-logins','--secrets-file',str(p/'database-logins.json')],'database-logins.json',dict(os.environ,OPS_BOOTSTRAP_DATABASE_URL=dsn(pg)))
 run([str(Path('/Users/mssc/Documents/Code/ops/platform/artifacts/current-release/tools/db-migrate')),'-dir','migrations','-to','80'],'database-migration-80.log',dict(os.environ,SP03_MIGRATION_DATABASE_URL=dsn(logins['migration'],role='migration_role')))
 before=json.loads(query("SELECT json_build_object('tenants',(SELECT count(*) FROM platform.tenants),'audits',(SELECT count(*) FROM audit.records),'findings',(SELECT count(*) FROM finding.records),'incidents',(SELECT count(*) FROM incident.records),'version',(SELECT max(version_id) FROM public.goose_db_version WHERE is_applied))"));assert before==dict(tenants=0,audits=0,findings=0,incidents=0,version=80);(e/'database-before-tenant.json').write_text(json.dumps(before,indent=2)+'\n')
 tenant=json.loads((e/'isolated-install-inputs.json').read_text())['tenantId'];assert tenant!='00092ac6-6a9d-4e00-a538-d5e6c19faf62';config={'tenantId':tenant,'databaseUrl':dsn(logins['migration']),'tenantSlug':'primary','tenantDisplayName':'运维平台','adminLoginName':'ops-admin','adminDisplayName':'平台管理员'}
 for name,data in [('first-tenant.json',json.dumps(config)),('administrator-initial-password',secrets.token_urlsafe(36))]:
  with(p/name).open('x')as f:f.write(data)
 run([str(r.parent/'tools/opsctl'),'bootstrap','first-tenant-native','--input',str(p/'first-tenant.json'),'--password-file',str(p/'administrator-initial-password')],'first-tenant-native.json')
 runtime={'apiDatabaseURL':dsn(logins['api'],'ops-postgresql.ops-system.svc.cluster.local:5432'),'workerDatabaseURL':dsn(logins['worker'],'ops-postgresql.ops-system.svc.cluster.local:5432'),'archiveTenantCredentials':(p/'archive-credentials.json').read_text()};(p/'runtime-secret.json').write_text(json.dumps(runtime));assert query("SELECT count(*) FROM platform.tenants WHERE tenant_id='00092ac6-6a9d-4e00-a538-d5e6c19faf62'")=='0'
finally:pf.terminate();pf.wait(timeout=10)
print('Empty database verified; migrations 1→80 and a new native tenant initialized without previous records.')
