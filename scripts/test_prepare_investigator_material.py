import importlib.util
import hashlib
import json
from pathlib import Path
import tempfile
import unittest

spec = importlib.util.spec_from_file_location('investigator_material', Path(__file__).with_name('prepare-investigator-material.py'))
material = importlib.util.module_from_spec(spec)
spec.loader.exec_module(material)


class ReviewedOfflineSource(unittest.TestCase):
    def test_exact_reviewed_source_and_missing_version_architecture_or_changed_bytes(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root/'material/sources/original.tar.gz'
            source.parent.mkdir(parents=True)
            source.write_bytes(b'original publisher archive')
            entry = {'name': 'native-package', 'version': '1.2.0', 'path': 'sources/original.tar.gz',
                     'url': 'https://publisher.example/original.tar.gz',
                     'sha256': 'sha256:'+hashlib.sha256(source.read_bytes()).hexdigest()}
            review = root/'third_party/admission/sp06-investigator-license-review.json'
            review.parent.mkdir(parents=True)
            review.write_text(json.dumps({'pythonPackages': [{'name': 'native-package', 'version': '1.2.0', 'source': entry}]}))
            self.assertEqual(material.reviewed_cached_source(root, root/'material', 'native-package', '1.2.0', 'arm64'), entry)
            with self.assertRaises(ValueError):
                material.reviewed_cached_source(root, root/'material', 'native-package', '1.3.0', 'arm64')
            with self.assertRaises(FileNotFoundError):
                material.reviewed_cached_source(root, root/'material', 'native-package', '1.2.0', 'amd64')
            source.write_bytes(b'changed')
            with self.assertRaises(ValueError):
                material.reviewed_cached_source(root, root/'material', 'native-package', '1.2.0', 'arm64')
            source.unlink()
            with self.assertRaises(ValueError):
                material.reviewed_cached_source(root, root/'material', 'native-package', '1.2.0', 'arm64')


if __name__ == '__main__':
    unittest.main()
