"""Use the shared pixel primitive to report raw demo differences separately."""
import importlib.util
import json
from pathlib import Path
import sys
module_path = Path(__file__).with_name('compare-page-pixels.py')
spec = importlib.util.spec_from_file_location('page_pixels', module_path)
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
directory = Path(sys.argv[1])
report = json.loads((directory / 'raw-original-captures.json').read_text())
report['comparison'] = [dict(id=state['id'], **module.compare(directory, state['product'], state['original'], state['id'] + '-original-difference.png')) for state in report['states']]
report['passed'] = sum(row['status'] == 'passed' for row in report['comparison'])
report['status'] = 'different_original_demo_retained'
(directory / 'raw-original-comparison.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
print(json.dumps({'status': report['status'], 'passed': report['passed'], 'compared': len(report['comparison'])}))
