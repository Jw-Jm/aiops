#!/usr/bin/env python3
import hashlib,json,shutil,subprocess,tempfile,os
from pathlib import Path
ROOT=Path.cwd()
E=ROOT/'docs/evidence/arm64-release-qualification-20261130'
BASE=ROOT/'artifacts/current-release/resume-20261130'
temporary=BASE/'bundle'
manifest=json.loads((temporary/'bundle.lock.json').read_text())
trust=Path.home()/'.local/share/ops-platform/task-2.7-core/bundle-trust-public.pem'
public = BASE/'current-source-verification-public.pem'
if not public.exists():
    public.write_bytes(trust.read_bytes());public.chmod(0o444)
assert public.read_bytes()==trust.read_bytes()
for path in temporary.iterdir():
    assert path.is_file() and not path.is_symlink();path.chmod(0o555 if path.name == 'opsctl' else 0o444)
temporary.chmod(0o555)
image = subprocess.check_output(['docker','image','inspect','ops.local/ops-candidate-arm64/platform-api:20261129','--format','{{.Id}}']).decode().strip()
info = json.loads(subprocess.check_output(['docker','image','inspect',image]))[0]
assert info['Os']=='linux' and info['Architecture']=='arm64'
with tempfile.TemporaryDirectory(prefix='ops-current-source-verify-') as scratch:
    os.chmod(scratch,0o777)
    command=['docker','run','--rm','--pull=never','--network','none','--read-only','--cap-drop=ALL','--security-opt','no-new-privileges','--user','65532:65532','--memory','2g','--cpus','2','-e','TMPDIR=/scratch','-e','GOMAXPROCS=2','-e','GOMEMLIMIT=1GiB','--mount','type=bind,source='+scratch+',target=/scratch','--mount','type=bind,source='+str(ROOT/'artifacts/current-release/project-advance-20261129/runtime-transport-fix-arm64')+',target=/tool,readonly','--mount','type=bind,source='+str(temporary)+',target=/release,readonly','--mount','type=bind,source='+str(public)+',target=/trust.pem,readonly','--entrypoint','/tool/opsctl',image,'bundle','verify','--manifest','/release/bundle.lock.json','--signature','/release/bundle.lock.sig','--payload','/release/payload.tar.zst','--key','/trust.pem']
    result=subprocess.run(command,capture_output=True,timeout=300)
    (E/'current-source-native-package-verification.stderr').write_bytes(result.stderr)
    assert result.returncode==0,'native signed-material verification failed'
    assert not list(Path(scratch).iterdir()), 'verification must clear extraction scratch'
verified=json.loads(result.stdout)
assert verified['signatureVerified'] and verified['payloadDigest']==manifest['payload']['digest'] and verified['payloadFilesVerified']==102
(E/'candidate-native-bundle-verification.json').write_text(json.dumps(verified,indent=2)+'\n')

public.unlink()
print('Native independent signature and all 102 files verified')
