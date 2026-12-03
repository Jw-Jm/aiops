// Separate diagnostic against unmodified, frozen original demo HTML.
import {chromium} from '@playwright/test';
import {readFile,writeFile} from 'node:fs/promises';
import {resolve,join} from 'node:path';
import {createHash} from 'node:crypto';
import assert from 'node:assert/strict';
const directory=resolve(process.argv[2]),base=process.argv[3]||'http://127.0.0.1:18382';
const packageRoot='/Users/mssc/Documents/Code/ops/ui-handoff/ops-platform-v1.2-20261020';
const captures=JSON.parse(await readFile(join(directory,'pixel-captures.json'),'utf8'));
const files=['shared/platform.css',...captures.states.map(s=>`slices/${s.id}/index.html`)];
const hashes=async()=>Object.fromEntries(await Promise.all(files.map(async f=>[f,createHash('sha256').update(await readFile(join(packageRoot,f))).digest('hex')])));
const before=await hashes();
const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true,args:['--force-color-profile=srgb','--disable-partial-raster']});
const context=await browser.newContext({viewport:{width:1440,height:960},deviceScaleFactor:1,locale:'zh-CN',timezoneId:'Asia/Shanghai',colorScheme:'light'});
const page=await context.newPage();const states=[];
try{
 for(const state of captures.states){
  await page.goto(`${base}/slices/${state.id}/index.html`);await page.waitForFunction(()=>document.documentElement.dataset.sliceReady==='true');await page.evaluate(()=>document.fonts.ready);await page.mouse.move(0,0);
  const original=`${state.id}-original-prototype.png`;await page.screenshot({path:join(directory,original),animations:'disabled'});states.push({id:state.id,product:state.product,original});
 }
 const after=await hashes();assert.deepEqual(after,before,'Original prototype changed');
 await writeFile(join(directory,'raw-original-captures.json'),JSON.stringify({kind:'unmodified-original-demo-diagnostic',status:'diagnostic_only',scope:'Separate original prototype comparison; does not replace security extension acceptance or claim live data.',states,originalIntegrity:{before,after}},null,2)+'\n');
}finally{await browser.close()}
