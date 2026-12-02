import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from PIL import Image

spec = importlib.util.spec_from_file_location('page_pixels', Path(__file__).with_name('compare-page-pixels.py'))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class PagePixelChecks(unittest.TestCase):
    def setUp(self):
        self.work = tempfile.TemporaryDirectory()
        self.addCleanup(self.work.cleanup)
        self.p = Path(self.work.name)
        Image.new('RGB', (1440, 960), 'white').save(self.p / 'reference.png')
        Image.new('RGB', (1440, 960), 'white').save(self.p / 'product.png')
        mutated = Image.new('RGB', (1440, 960), 'white')
        mutated.putpixel((7, 9), (0, 0, 0))
        mutated.save(self.p / 'mutated.png')
        self.data = {'baselineVersion': 'test-only', 'states': [{'id': 'SL-test', 'product': 'product.png', 'reference': 'reference.png'}],
                     'referenceIntegrity': {'before': {'test-reference': 'fixed'}, 'after': {'test-reference': 'fixed'}},
                     'repeatCaptureIdentical': True,
                     'negativeChecks': [{'name': 'product-css', 'product': 'mutated.png', 'reference': 'reference.png', 'goldenReference': 'reference.png'}]}

    def run_capture(self):
        (self.p / 'pixel-captures.json').write_text(json.dumps(self.data))
        return module.run(self.p, ['SL-test'])

    def test_identical_and_one_pixel_negative(self):
        r = self.run_capture()
        self.assertEqual(r['status'], 'passed')
        self.assertEqual(r['negativeChecks'][0]['differentPixels'], 1)

    def test_one_different_pixel_fails(self):
        self.data['states'][0]['product'] = 'mutated.png'
        self.assertEqual(self.run_capture()['status'], 'failed')

    def test_no_negative_is_not_acceptance(self):
        self.data['negativeChecks'] = []
        self.assertEqual(self.run_capture()['status'], 'failed')

    def test_reference_mutation_rejected(self):
        self.data['referenceIntegrity']['after']['test-reference'] = 'changed'
        with self.assertRaises(ValueError):
            self.run_capture()

    def test_missing_state_rejected(self):
        self.data['states'] = []
        with self.assertRaises(ValueError):
            self.run_capture()


if __name__ == '__main__':
    unittest.main()
