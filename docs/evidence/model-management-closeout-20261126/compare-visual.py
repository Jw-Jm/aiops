"""Strict same-browser pixel comparison; no masks or accepted differences inferred."""
import json
from pathlib import Path
from PIL import Image, ImageChops

root=Path(__file__).resolve().parent
directory=root/'browser-retry'
browser=json.loads((directory/'browser.json').read_text())
assert browser['status']=='passed_interactions_visual_comparison_required'
results=[]
for record in browser['slices']:
    product=Image.open(directory/record['product']).convert('RGB')
    reference=Image.open(directory/record['reference']).convert('RGB')
    assert product.size==reference.size==(1440,960)
    diff=ImageChops.difference(product,reference)
    channels=diff.split()
    mask=ImageChops.lighter(ImageChops.lighter(channels[0],channels[1]),channels[2]).point(lambda v:255 if v else 0)
    different=mask.histogram()[255]
    name=record['id']+'-difference.png'
    diff.save(directory/name)
    results.append({'id':record['id'],'width':1440,'height':960,'differentPixels':different,
                    'totalPixels':1440*960,'differenceFraction':different/(1440*960),
                    'status':'passed' if different==0 else 'failed',
                    'product':record['product'],'reference':record['reference'],'difference':name})
report={'kind':'strict-pixel-comparison','masks':[],'tolerance':0,'slices':results,
        'passed':sum(r['status']=='passed' for r in results),'failed':sum(r['status']=='failed' for r in results),
        'scope':'Actual isolated role/data/admission/MFA states differ from the demonstration reference. These differences are recorded, not waived or silently masked. Full visual acceptance is not established.'}
(root/'visual-comparison.json').write_text(json.dumps(report,ensure_ascii=False,indent=2)+'\n')
print(json.dumps({'compared':len(results),'passed':report['passed'],'failed':report['failed']}))
