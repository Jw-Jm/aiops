"""Run disposable native ARM64 database/browser checks; never target the platform."""
import argparse
import json
import os
from pathlib import Path
import secrets
import subprocess
import time

parser=argparse.ArgumentParser()
parser.add_argument('--browser-only',action='store_true')
parser.add_argument('--http-only',action='store_true')
parser.add_argument('--run',help='Explicit Go test selection for a targeted regression')
parser.add_argument('--visual-baseline',action='store_true')
parser.add_argument('--pixel-acceptance',action='store_true')
parser.add_argument('--evidence-dir',type=Path,help='Separate pixel regression evidence directory')
args=parser.parse_args()
if args.visual_baseline and not args.browser_only:parser.error('--visual-baseline requires --browser-only')
if args.pixel_acceptance and not args.visual_baseline:parser.error('--pixel-acceptance requires --visual-baseline')
root=Path.cwd()
out=root/'docs/evidence/model-management-closeout-20261126'
name='ops-model-closeout-20261126'
if args.visual_baseline:name+='-visual'
if args.run:name+='-targeted'
image='sha256:75731e2765e7d0c8bb7dea960ef3bdcde68d16314991ab2057a2a74ea0fff257'
password=secrets.token_hex(20)
subprocess.run(['docker','run','-d','--pull=never','--name',name,'--label','ops.platform.test=model-management-closeout-20261126','--tmpfs','/var/lib/postgresql/data:rw','-e','POSTGRES_PASSWORD='+password,'-p','127.0.0.1::5432',image],check=True,stdout=subprocess.DEVNULL)
try:
    for _ in range(60):
        if subprocess.run(['docker','exec',name,'pg_isready','-U','postgres'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL).returncode==0:break
        time.sleep(.5)
    port=subprocess.check_output(['docker','port',name,'5432/tcp'],text=True).strip().split(':')[-1]
    env={**os.environ,'SP03_TEST_DATABASE_URL':f'postgres://postgres:{password}@127.0.0.1:{port}/postgres?sslmode=disable','OPS_MODEL_BROWSER_OUTPUT':str(out/('browser-retry' if args.browser_only else 'browser'))}
    if args.browser_only:env['OPS_MODEL_BROWSER_ONLY']='1'
    if args.visual_baseline:
        env['OPS_MODEL_VISUAL_BASELINE']=str(root/'docs/plans/ui-v12-replication-20261021/model-security-visual-baseline-v1.json')
        env['OPS_MODEL_BROWSER_OUTPUT']=str(root/'docs/evidence/model-security-visual-baseline-20261126/browser')
    if args.pixel_acceptance:
        env['OPS_MODEL_PIXEL_REFERENCE']='/tmp/ops-model-security-reference-dist'
        env['OPS_MODEL_BROWSER_OUTPUT']=str((args.evidence_dir or root/'docs/evidence/model-security-pixels-20261127').resolve()/'browser')
    if args.http_only:env.pop('OPS_MODEL_BROWSER_OUTPUT',None)
    basename='integration-runtime-final' if args.run else ('integration-http-final' if args.http_only else ('integration-retry' if args.browser_only else 'integration'))
    if args.visual_baseline:basename='integration-security-visual'
    if args.pixel_acceptance:
        out=(args.evidence_dir or root/'docs/evidence/model-security-pixels-20261127').resolve()
        out.mkdir(parents=True,exist_ok=True)
        basename='integration'
    with (out/(basename+'.log')).open('w') as log:
        result=subprocess.run(['go','test','./test/integration','-run',args.run or 'TestModelJobCredentialRotationAndDisable|TestModelConnectionAdminLifecycle|TestMigrationsAndRoles|TestMigrationScriptsAreForwardOnlyAndContiguous','-count=1','-timeout=15m','-v'],env=env,stdout=log,stderr=subprocess.STDOUT)
    report={'integrationExitCode':result.returncode,'architecture':'arm64','isolated':True,'mainEnvironmentModified':False,'browserOnly':args.browser_only}
finally:
    subprocess.run(['docker','rm','-f',name],check=True,stdout=subprocess.DEVNULL)
report['testContainerRemoved']=True
if args.pixel_acceptance and result.returncode == 0:
    with (out/'pixel-comparison.log').open('w') as log:
        pixels=subprocess.run(['python3','web/tests/v12/compare-model-security-pixels.py',str(out/'browser')],stdout=log,stderr=subprocess.STDOUT)
    report['pixelComparisonExitCode']=pixels.returncode

(out/(basename+'.json')).write_text(json.dumps(report,indent=2)+'\n')
print(json.dumps(report))
raise SystemExit(result.returncode or report.get('pixelComparisonExitCode',0))
