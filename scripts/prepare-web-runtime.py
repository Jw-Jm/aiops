#!/usr/bin/env python3
"""Reuse exact publisher runtime files from an independently verified OCI archive.

The caller supplies the signed inventory digest. No process is started and no
network is accessed. The output contains no previous application's HTML/assets.
"""
import argparse,hashlib,json,subprocess,shutil,re,tarfile
from pathlib import Path


def prepare(archive, expected, reference, output):
    with archive.open('rb') as f:
        if 'sha256:'+hashlib.file_digest(f,'sha256').hexdigest()!=expected:
            raise ValueError('runtime archive differs from signed inventory')
    if not re.fullmatch(r'.+@sha256:[0-9a-f]{64}',reference):
        raise ValueError('runtime reference must be immutable')
    with tarfile.open(archive) as source:
        index=json.load(source.extractfile('index.json'))
    if not any(d.get('annotations',{}).get('org.opencontainers.image.ref.name')==reference and d.get('digest')==reference.rsplit('@',1)[1] for d in index.get('manifests',[])):
        raise ValueError('runtime reference does not belong to verified archive')
    def run(args): return subprocess.check_output(['docker','--context','orbstack',*args],stderr=subprocess.PIPE)
    run(['image','load','--platform','linux/arm64','--input',str(archive)])
    container=run(['create','--pull=never','--platform','linux/arm64','--entrypoint','/usr/sbin/nginx',reference]).decode().strip()
    selected=['/usr/sbin/nginx','/etc/nginx/mime.types','/lib','/usr/lib']
    root=output/'runtime-root'
    if root.exists(): shutil.rmtree(root)
    root.mkdir(parents=True)
    try:
        for name in selected:
            destination=root/name.lstrip('/')
            destination.parent.mkdir(parents=True,exist_ok=True)
            run(['cp',container+':'+name,str(destination)])
    finally: run(['rm',container])
    assert not(root/'usr/share/nginx/html').exists()
    files={str(p.relative_to(root)):'sha256:'+hashlib.sha256(p.read_bytes()).hexdigest() for p in root.rglob('*') if p.is_file() and not p.is_symlink()}
    (output/'runtime-files.json').write_text(json.dumps(dict(sourceArchiveDigest=expected,files=files),indent=2)+'\n')

if __name__=='__main__':
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument('--archive',type=Path,required=True);p.add_argument('--digest',required=True);p.add_argument('--reference',required=True);p.add_argument('--output',type=Path,required=True)
    a=p.parse_args();prepare(a.archive,a.digest,a.reference,a.output)
