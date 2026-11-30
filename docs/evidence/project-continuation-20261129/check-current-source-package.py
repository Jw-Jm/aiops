#!/usr/bin/env python3
"""Build and verify the same release format, then retain metadata only until runtime qualification."""
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import os

ROOT = Path.cwd()
E = ROOT/'docs/evidence/project-continuation-20261129'
BASE = ROOT/'artifacts/current-release/project-advance-20261129'
temporary = BASE/'current-source-package-verification'
metadata = E/'current-source-package-pending-qualification'
assert not metadata.exists()
key = Path.home()/'.local/share/ops-platform/task-2.7-core/bundle-signing-key.pem'
trust = Path.home()/'.local/share/ops-platform/task-2.7-core/bundle-trust-public.pem'
spec = BASE/'materials-transport-fix/build-spec.json'
source = json.loads((E/'transport-source-binding-verification.json').read_text())
assert source['runtimeSourceFilesMatchCurrentRoot'] and source['firstPartyFiles']==5634
if not temporary.exists():
    with (E/'current-source-package-build.log').open('wb') as log:
        subprocess.run([str(BASE/'opsctl-host'),'bundle','build','--architecture','linux/arm64','--spec',str(spec),'--output',str(temporary),'--signing-key',str(key)],stdout=log,stderr=subprocess.STDOUT,check=True)
manifest = json.loads((temporary/'bundle.lock.json').read_text())
assert manifest['architecture']=='linux/arm64' and manifest['bundleId']=='ops-current-arm64' and manifest['platformVersion']=='1.1.0'
assert len(manifest['materials'])==34 and len(manifest['payload']['files'])==102
assert next(m['digest'] for m in manifest['materials'] if m['name']=='opsctl-source')==source['platformSourceDigest']
public = BASE/'current-source-verification-public.pem'
if not public.exists():
    public.write_bytes(trust.read_bytes());public.chmod(0o444)
assert public.read_bytes()==trust.read_bytes()
for path in temporary.iterdir():
    assert path.is_file() and not path.is_symlink();path.chmod(0o444)
temporary.chmod(0o555)
image = subprocess.check_output(['docker','image','inspect','ops.local/ops-candidate-arm64/platform-api:20261129','--format','{{.Id}}']).decode().strip()
info = json.loads(subprocess.check_output(['docker','image','inspect',image]))[0]
assert info['Os']=='linux' and info['Architecture']=='arm64'
with tempfile.TemporaryDirectory(prefix='ops-current-source-verify-') as scratch:
    os.chmod(scratch,0o777)
    command=['docker','run','--rm','--pull=never','--network','none','--read-only','--cap-drop=ALL','--security-opt','no-new-privileges','--user','65532:65532','--memory','2g','--cpus','2','-e','TMPDIR=/scratch','-e','GOMAXPROCS=2','-e','GOMEMLIMIT=1GiB','--mount','type=bind,source='+scratch+',target=/scratch','--mount','type=bind,source='+str(BASE/'runtime-transport-fix-arm64')+',target=/tool,readonly','--mount','type=bind,source='+str(temporary)+',target=/release,readonly','--mount','type=bind,source='+str(public)+',target=/trust.pem,readonly','--entrypoint','/tool/opsctl',image,'bundle','verify','--manifest','/release/bundle.lock.json','--signature','/release/bundle.lock.sig','--payload','/release/payload.tar.zst','--key','/trust.pem']
    result=subprocess.run(command,capture_output=True,timeout=300)
    (E/'current-source-native-package-verification.stderr').write_bytes(result.stderr)
    assert result.returncode==0,'native signed-material verification failed'
    assert not list(Path(scratch).iterdir()), 'verification must clear extraction scratch'
verified=json.loads(result.stdout)
assert verified['signatureVerified'] and verified['payloadDigest']==manifest['payload']['digest'] and verified['payloadFilesVerified']==102
(E/'current-source-native-package-verification.json').write_text(json.dumps(verified,indent=2)+'\n')
metadata.mkdir()
for name in ['bundle.lock.json','bundle.lock.sig','payload.sha256']:
    shutil.copy2(temporary/name,metadata/name)
head=subprocess.check_output(['git','rev-parse','HEAD']).decode().strip()
(metadata/'source-binding.json').write_text(json.dumps(dict(sourceCommit=head,sourceCommitMeaning='current runtime inputs verified against working tree; no signed installer runtime qualification claimed',platformSourceDigest=source['platformSourceDigest'],firstPartyFiles=5634,payloadDigest=verified['payloadDigest'],sourceVerification='docs/evidence/project-continuation-20261129/transport-source-binding-verification.json',runtimeQualification='pending'),indent=2)+'\n')
temporary.chmod(0o755)
shutil.rmtree(temporary)
public.unlink()
assert list((ROOT/'artifacts/current-release').rglob('payload.tar.zst'))==[ROOT/'artifacts/current-release/arm64/payload.tar.zst']
record=dict(status='signature_and_files_passed_runtime_qualification_pending',payloadDigest=verified['payloadDigest'],platformSourceDigest=source['platformSourceDigest'],platformVersion='1.1.0',bundleID='ops-current-arm64',architecture='linux/arm64',nativeImage=image,files=102,materials=34,signatureVerified=True,network='none',nonRoot=True,readOnly=True,privateKeyEnteredContainer=False,publicKeySHA256='sha256:'+hashlib.sha256(trust.read_bytes()).hexdigest(),temporaryInstallerPayloadRemoved=True,canonicalPayloadCount=1,canonicalPayloadUnchanged=True,signedMetadata=str(metadata.relative_to(ROOT)),installed=False,promoted=False,scope='same single-release workflow, temporary native signature/file check only; no alternate installer retained, no post-fix deployment or real certificate-lifetime acceptance')
(E/'current-source-package-check.json').write_text(json.dumps(record,indent=2)+'\n')
print('Current-source package signature/files verified natively; metadata retained, no alternate installer or runtime promotion')
