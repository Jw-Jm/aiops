"""Compare declared page states: full frame, zero masks and zero tolerance."""
import argparse
import json
from pathlib import Path
from PIL import Image, ImageChops


def compare(directory, actual, expected, difference):
    a = Image.open(directory / actual).convert('RGB')
    b = Image.open(directory / expected).convert('RGB')
    if a.size != b.size or a.size != (1440, 960):
        raise ValueError('Every viewport must be 1440x960 without resampling')
    delta = ImageChops.difference(a, b)
    channels = delta.split()
    mask = ImageChops.lighter(ImageChops.lighter(channels[0], channels[1]), channels[2]).point(lambda n: 255 if n else 0)
    count = mask.histogram()[255]
    delta.save(directory / difference)
    return {'product': actual, 'reference': expected, 'difference': difference,
            'differentPixels': count, 'differenceBounds': delta.getbbox(),
            'status': 'passed' if count == 0 else 'failed'}


def run(directory, expected_ids):
    captures = json.loads((directory / 'pixel-captures.json').read_text())
    states = captures['states']
    ids = [s['id'] for s in states]
    if len(ids) != len(set(ids)) or set(ids) != set(expected_ids):
        raise ValueError('Missing, unexpected or duplicate page states')
    integrity = captures['referenceIntegrity']
    if not integrity['before'] or integrity['before'] != integrity['after']:
        raise ValueError('Independent reference changed during capture')
    results = []
    for state in states:
        record = compare(directory, state['product'], state['reference'], state['id'] + '-difference.png')
        record['id'] = state['id']
        record['supplements'] = [compare(directory, s['product'], s['reference'], state['id'] + '-bottom-' + str(i) + '-difference.png') for i, s in enumerate(state.get('supplements', []))]
        if any(s['status'] != 'passed' for s in record['supplements']):
            record['status'] = 'failed'
        results.append(record)
    negatives = []
    for i, negative in enumerate(captures.get('negativeChecks', [])):
        mutation = compare(directory, negative['product'], negative['reference'], 'negative-' + str(i) + '-difference.png')
        unchanged = compare(directory, negative['reference'], negative['goldenReference'], 'negative-' + str(i) + '-reference-difference.png')
        negatives.append({'name': negative['name'], 'differentPixels': mutation['differentPixels'],
                          'referenceUnchangedPixels': unchanged['differentPixels'],
                          'passed': mutation['differentPixels'] > 0 and unchanged['differentPixels'] == 0})
    passed = sum(r['status'] == 'passed' for r in results)
    negative_ok = bool(negatives) and all(n['passed'] for n in negatives)
    repeat_ok = captures.get('repeatCaptureIdentical') is True
    report = {'kind': 'independent-page-full-frame-pixel-comparison', 'baselineVersion': captures['baselineVersion'],
              'canvas': {'width': 1440, 'height': 960, 'deviceScaleFactor': 1}, 'masks': [], 'tolerance': 0,
              'states': results, 'compared': len(results), 'passed': passed, 'negativeChecks': negatives,
              'repeatCaptureIdentical': repeat_ok, 'referenceIntegrity': integrity,
              'status': 'passed' if passed == len(expected_ids) and negative_ok and repeat_ok else 'failed'}
    (directory / 'pixel-comparison.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    return report


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('directory', type=Path)
    parser.add_argument('--expected', nargs='+', required=True)
    args = parser.parse_args()
    result = run(args.directory, args.expected)
    print(json.dumps({k: result[k] for k in ['status', 'compared', 'passed', 'negativeChecks']}))
    raise SystemExit(0 if result['status'] == 'passed' else 1)
