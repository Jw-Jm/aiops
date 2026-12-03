import {chromium} from '@playwright/test';
import {readFile,mkdir,writeFile} from 'node:fs/promises';
import {join,resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
import {createHash} from 'node:crypto';
import assert from 'node:assert/strict';
import {detailVisualResponse} from './detail-visual-api.mjs';
import {installPageVisualFixture,pageVisualFixture as f,settlePageVisual} from './page-visual-fixture.mjs';
const base=process.argv[2]||'http://127.0.0.1:18381';
const output=resolve(process.argv[3]||'../docs/evidence/ui-detail-pixels-20261202/attempt-01');
await mkdir(output);
const referenceDir=fileURLToPath(new URL('./detail-security-reference/',import.meta.url)), sharedDir=fileURLToPath(new URL('./page-visual-reference/',import.meta.url));
const baseline=JSON.parse(await readFile(join(referenceDir,'baseline.json'),'utf8'));
const paths=[...Object.keys(baseline.referenceSHA256).map(n=>join(referenceDir,n)),join(referenceDir,'baseline.json'),...['Shell.tsx','design.css','baseline.json'].map(n=>join(sharedDir,n)),fileURLToPath(new URL('./page-visual-data.mjs',import.meta.url))];
const hashes=async()=>Object.fromEntries(await Promise.all(paths.map(async path=>[path,createHash('sha256').update(await readFile(path)).digest('hex')])));
for(const [name,hash] of Object.entries(baseline.referenceSHA256))assert.equal(createHash('sha256').update(await readFile(join(referenceDir,name))).digest('hex'),hash,'detail reference drift '+name);
const before=await hashes();
const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true,args:['--force-color-profile=srgb','--disable-partial-raster']});
const context=await browser.newContext({viewport:{width:1440,height:960},deviceScaleFactor:1,locale:'zh-CN',timezoneId:'Asia/Shanghai',colorScheme:'light'});
const page=await context.newPage(),reference=await context.newPage();
const errors=[],referenceAPI=[];page.on('pageerror',e=>errors.push(e.message));reference.on('pageerror',e=>errors.push('reference: '+e.message));reference.on('request',r=>{if(new URL(r.url()).pathname.startsWith('/api/'))referenceAPI.push(r.url())});
page.setDefaultTimeout(15_000);reference.setDefaultTimeout(15_000);
const fixture=await installPageVisualFixture(page,{handler:detailVisualResponse});
const captures={kind:'detail-security-full-frame-pixels',baselineVersion:baseline.version,states:[],referenceIntegrity:{before},repeatCaptureIdentical:false,negativeChecks:[],dataBoundary:'Declared protocol responses; actual production router/AppShell and detail component. No actual login, source or backend acceptance is claimed.'};
const dimensions=async side=>side.evaluate(()=>{
 const describe=e=>({clientWidth:e.clientWidth,clientHeight:e.clientHeight,scrollWidth:e.scrollWidth,scrollHeight:e.scrollHeight,overflowX:e.scrollWidth>e.clientWidth+1,overflowY:e.scrollHeight>e.clientHeight+1});
 return {page:describe(document.scrollingElement),viewport:{width:innerWidth,height:innerHeight},layers:[...document.querySelectorAll('.ant-modal-body,.ant-drawer-body')].filter(e=>e.getBoundingClientRect().width>0&&e.getBoundingClientRect().height>0).map(e=>({className:e.className,...describe(e)}))};
});
const screenshot=async (side,name)=>{await settlePageVisual(side);return side.screenshot({path:join(output,name),animations:'disabled'})};
try{
 for(const state of baseline.states){
  await page.goto(`${base}/resources/detail?`+new URLSearchParams({clusterUid:f.identity.clusterUid,canonicalId:f.root.canonicalId,tab:state.tab}));
  await page.getByRole('heading',{name:f.root.name,exact:true}).waitFor();
  await reference.goto(`${base}/tests/v12/detail-security-reference/index.html?state=${state.id}`);
  await reference.getByRole('heading',{name:f.root.name,exact:true}).waitFor();
  if(state.id==='SL-028')await page.getByText('交易网关 / 生产 · 交易平台组 / 陈宇',{exact:true}).waitFor();
  if(state.id==='SL-192')await page.locator('.v12-detail-svg path').first().waitFor();
  if(state.id==='SL-194')await page.getByText(f.incident.incidentId,{exact:true}).waitFor();
  const product=`${state.id}-product.png`,ref=`${state.id}-reference.png`;
  await screenshot(page,product);await screenshot(reference,ref);
  const record={id:state.id,product,reference:ref,supplements:[],diagnostic:{product:await page.locator('.v12-detail-meta p').allTextContents(),reference:await reference.locator('.v12-detail-meta p').allTextContents()}};
  record.dimensions={product:await dimensions(page),reference:await dimensions(reference)};
  const productHeight=await page.evaluate(()=>document.documentElement.scrollHeight),referenceHeight=await reference.evaluate(()=>document.documentElement.scrollHeight);
  if(productHeight>960||referenceHeight>960){await page.evaluate(()=>scrollTo(0,document.documentElement.scrollHeight));await reference.evaluate(()=>scrollTo(0,document.documentElement.scrollHeight));const p=`${state.id}-bottom-product.png`,r=`${state.id}-bottom-reference.png`;await screenshot(page,p);await screenshot(reference,r);record.supplements.push({product:p,reference:r});await page.evaluate(()=>scrollTo(0,0));await reference.evaluate(()=>scrollTo(0,0));}
  if(state.id==='SL-192'){
   const first=await screenshot(page,'SL-192-repeat-first.png'),repeat=await screenshot(page,'SL-192-repeat-second.png');assert.deepEqual(first,repeat,'detail capture is not stable');captures.repeatCaptureIdentical=true;
   const mutation=await page.addStyleTag({content:'.v12-detail-svg path{stroke:#ff0000!important}'});
   await screenshot(page,'negative-svg-product.png');await mutation.evaluate(e=>e.remove());await screenshot(reference,'negative-svg-reference-unchanged.png');
   captures.negativeChecks.push({name:'product-only SVG edge stroke change detected',product:'negative-svg-product.png',reference:'negative-svg-reference-unchanged.png',goldenReference:ref});
  }
  captures.states.push(record);
 }
 assert.equal(errors.length,0,JSON.stringify(errors));assert.equal(fixture.unhandled.length,0,JSON.stringify(fixture.unhandled));assert.equal(referenceAPI.length,0,'reference called product API');
 captures.referenceIntegrity.after=await hashes();assert.deepEqual(captures.referenceIntegrity.after,before,'reference changed during capture');captures.status='captured';
}catch(error){captures.status='failed';captures.failure=error.message;await page.screenshot({path:join(output,'failure.png'),animations:'disabled'});throw error}
finally{captures.errors=errors;captures.unhandled=fixture.unhandled;captures.referenceAPIRequests=referenceAPI.length;await writeFile(join(output,'pixel-captures.json'),JSON.stringify(captures,null,2)+'\n');await browser.close();}
