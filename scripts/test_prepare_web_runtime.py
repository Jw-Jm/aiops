import hashlib
import importlib.util
import io
import json
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch

spec=importlib.util.spec_from_file_location('runtime',Path(__file__).with_name('prepare-web-runtime.py'))
runtime=importlib.util.module_from_spec(spec)
spec.loader.exec_module(runtime)

class RuntimePreparationTests(unittest.TestCase):
    def test_untrusted_archive_and_unrelated_reference_never_reach_docker(self):
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory);archive=root/'runtime.tar';ref='ops.local/runtime@sha256:'+'a'*64
            raw=json.dumps({'manifests':[{'digest':'sha256:'+'a'*64,'annotations':{'org.opencontainers.image.ref.name':ref}}]}).encode()
            with tarfile.open(archive,'w') as t:
                member=tarfile.TarInfo('index.json');member.size=len(raw);t.addfile(member,io.BytesIO(raw))
            digest='sha256:'+hashlib.sha256(archive.read_bytes()).hexdigest()
            with patch.object(runtime.subprocess,'check_output') as docker:
                for expected,reference in [('sha256:'+'0'*64,ref),(digest,'ops.local/runtime:latest'),(digest,'ops.local/other@sha256:'+'b'*64)]:
                    with self.assertRaises(ValueError):runtime.prepare(archive,expected,reference,root/'out')
                docker.assert_not_called()
            commands=[]
            def command(args,**kwargs):
                commands.append(args)
                if args[3]=='create':return b'container'
                if args[3]=='cp':
                    dest=Path(args[-1]);source=args[-2].split(':',1)[1]
                    if source in ['/lib','/usr/lib']:dest.mkdir();dest=dest/'runtime.so'
                    dest.write_bytes(b'reviewed runtime')
                return b''
            with patch.object(runtime.subprocess,'check_output',side_effect=command):runtime.prepare(archive,digest,ref,root/'out')
            self.assertTrue(all('run'not in args and 'start'not in args for args in commands))
            self.assertIn('--pull=never',next(args for args in commands if args[3]=='create'))
            self.assertFalse((root/'out/runtime-root/usr/share/nginx/html').exists())
            manifest=json.loads((root/'out/runtime-files.json').read_text());self.assertEqual(manifest['sourceArchiveDigest'],digest)
            self.assertEqual(len(manifest['files']),4)

if __name__=='__main__':unittest.main()
