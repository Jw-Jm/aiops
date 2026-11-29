"""Exact full-frame security-extension comparison. No masks or tolerances."""
import argparse
import json
from pathlib import Path
from PIL import Image, ImageChops

parser=argparse.ArgumentParser()
parser.add_argument('directory',type=Path)
args=parser.parse_args()
p=args.directory
captures=json.loads((p/'pixel-captures.json').read_text())

def compare(actual,expected,difference):
    a=Image.open(p/actual).convert('RGB')
    b=Image.open(p/expected).convert('RGB')
    assert a.size==b.size==(1440,960)
    delta=ImageChops.difference(a,b)
    mask=ImageChops.lighter(ImageChops.lighter(*delta.split()[:2]),delta.split()[2]).point(lambda x:255 if x else 0)
    count=mask.histogram()[255]
    delta.save(p/difference)
    return {'product':actual,'reference':expected,'difference':difference,'differentPixels':count,'differenceBounds':delta.getbbox(),'status':'passed' if count==0 else 'failed'}

ids=[s['id'] for s in captures['states']]
assert len(ids)==len(set(ids)),'Duplicate state captures'
results=[]
for state in captures['states']:
    r=compare(state['product'],state['reference'],state['id']+'-difference.png')
    r['id']=state['id']
    r['supplements']=[compare(s['product'],s['reference'],state['id']+f'-bottom-{i}-difference.png') for i,s in enumerate(state['supplements'])]
    if any(s['status']!='passed' for s in r['supplements']):r['status']='failed'
    results.append(r)
negative=compare('negative-product-css-mutation.png','negative-reference-unchanged.png','negative-difference.png')
reference_unchanged=compare('negative-reference-unchanged.png','SL-021-security-reference.png','negative-reference-difference.png')
negative_passed=negative['differentPixels']>0 and reference_unchanged['differentPixels']==0
report={'kind':'security-extension-full-frame-pixel-comparison','baselineVersion':captures['baselineVersion'],'sources':captures['sources'],'canvas':{'width':1440,'height':960,'deviceScaleFactor':1},'masks':[],'tolerance':0,'slices':results,'passed':sum(r['status']=='passed' for r in results),'compared':len(results),'negativeChecks':{'productCSSMutationDetected':negative_passed,'differentPixels':negative['differentPixels'],'referenceUnchangedPixels':reference_unchanged['differentPixels']},'repeatCaptureIdentical':captures['repeatCaptureIdentical']}
report['status']='passed' if set(ids)=={'SL-021','SL-173','SL-174','SL-175','SL-176','SL-090','SL-324','SL-091','SL-092'} and report['passed']==9 and negative_passed else 'failed'
(p.parent/'pixel-comparison.json').write_text(json.dumps(report,ensure_ascii=False,indent=2)+'\n')
print(json.dumps({k:report[k] for k in ['status','compared','passed','negativeChecks']}))
for r in results:print(r['id'],r['status'],r['differentPixels'],r['differenceBounds'],[s['differentPixels'] for s in r['supplements']])
raise SystemExit(0 if report['status']=='passed' else 1)
