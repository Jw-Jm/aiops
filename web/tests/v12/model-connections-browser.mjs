// Isolated real foundation/PG browser acceptance. No API interception or mocks.
import { chromium } from '@playwright/test';
import { readFile, mkdir, writeFile } from 'node:fs/promises';
import { createHmac } from 'node:crypto';
import assert from 'node:assert/strict';
import { join } from 'node:path';
import { createHash } from 'node:crypto';
import { openPixelReference } from './model-security-pixels.mjs';
import { inspectSecurityVisual } from './model-security-visual.mjs';
const config=JSON.parse(await readFile(process.argv[2],'utf8'));
const baselineRaw=config.visualBaseline?await readFile(config.visualBaseline):null;
const baseline=baselineRaw?JSON.parse(baselineRaw):null;
await mkdir(config.output,{recursive:true});
const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true,args:config.pixelReference?['--force-color-profile=srgb','--disable-partial-raster']:[]});
const context=await browser.newContext({ignoreHTTPSErrors:true,viewport:{width:1440,height:960},deviceScaleFactor:1,locale:'zh-CN',timezoneId:'Asia/Shanghai',colorScheme:'light'});
const report={kind:'isolated-real-api-model-ui',productionDeployment:false,externalModel:false,browser:browser.version(),canvas:{width:1440,height:960},slices:[],errors:[]};
const visual={kind:'security-extension-design-conformance',baselineVersion:baseline?.version,baselineSHA256:baselineRaw?createHash('sha256').update(baselineRaw).digest('hex'):null,masks:[],fullFramePixelAcceptance:false,states:[]};
const page=await context.newPage();
const pixels=config.pixelReference?await openPixelReference(context,config):null;
page.setDefaultTimeout(20000);
page.setDefaultNavigationTimeout(20000);
page.on('pageerror',error=>report.errors.push(error.message));
await context.addCookies([{name:config.cookieName,value:config.cookieValue,url:config.origin,secure:true,httpOnly:true,sameSite:'Strict'}]);
function totp(secret){
 let bits='';for(const c of secret.toUpperCase().replace(/=+$/,''))bits+='ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(c).toString(2).padStart(5,'0');
 const key=Buffer.from((bits.match(/.{8}/g)||[]).map(b=>parseInt(b,2)));
 const counter=Buffer.alloc(8);counter.writeBigUInt64BE(BigInt(Math.floor(Date.now()/30000)));
 const h=createHmac('sha1',key).update(counter).digest();const p=h[h.length-1]&15;
 return String((h.readUInt32BE(p)&0x7fffffff)%1000000).padStart(6,'0');
}
async function capture(id){
 await page.waitForTimeout(300); // Settle the real dialog mount/focus transition.
 await page.evaluate(()=>Promise.all(document.getAnimations().filter(a=>a.effect?.getTiming().iterations!==Infinity).map(a=>a.finished.catch(()=>{}))));
 await page.evaluate(()=>document.fonts.ready);
 if(baseline){
  visual.states.push(await inspectSecurityVisual(page,baseline,id));
  if(id==='SL-021'){
   const changed=structuredClone(baseline);
   changed.styleRules.find(r=>r.id==='shell-width').properties.width='239px';
   assert.equal((await inspectSecurityVisual(page,changed,id)).status,'failed','changed width must be rejected');
   changed.styleRules.find(r=>r.id==='shell-width').selector='.missing-design-target';
   assert.equal((await inspectSecurityVisual(page,changed,id)).status,'failed','missing required target must be rejected');
   visual.negativeChecks={changedWidthRejected:true,missingTargetRejected:true};
  }
 }
 if(pixels)await pixels.capture(page,id);
 else await page.screenshot({path:join(config.output,`${id}-product.png`),animations:'disabled'});
 report.slices.push({id,product:`${id}-product.png`,visual:'comparison_pending'});
}
async function close(){await page.keyboard.press('Escape');await page.locator('[role="dialog"]').waitFor({state:'hidden'});}
async function proof(){
 // Earlier HTTP fixture consumed this time slot; wait for a fresh real factor.
 await new Promise(r=>setTimeout(r,30000-Date.now()%30000+1100));
 await page.getByLabel('验证密码',{exact:true}).fill(config.password);
 await page.getByLabel('验证动态码',{exact:true}).fill(totp(config.totpSecret));
 await page.getByRole('button',{name:'验证本次操作',exact:true}).click();
 await page.getByRole('button',{name:'测试并接入',exact:true}).waitFor();
 await page.waitForFunction(()=>[...document.querySelectorAll('button')].some(b=>b.textContent.includes('测试并接入')&&!b.disabled));
 await page.getByLabel('验证动态码',{exact:true}).fill('');
 await page.getByLabel('验证密码',{exact:true}).fill('');
}
try{
 await page.goto(config.origin+'/access/models');
 await page.getByRole('heading',{name:'模型服务',exact:true}).waitFor();
 await page.locator('.v12-model-card').first().waitFor();
 const response=await context.request.get(config.origin+'/api/v1/admin/model-connections');assert.equal(response.status(),200);
 if(baseline){
  const connections=(await response.json()).data;
  assert.equal(await page.locator('.v12-model-card').count(),connections.length);
  for(const connection of connections){
   const card=page.locator('.v12-model-card').filter({has:page.getByRole('heading',{name:connection.modelID,exact:true})});
   assert.equal(await card.count(),1,'card model must match the actual API response');
   assert.equal(await card.getByText(connection.baseURL,{exact:true}).count(),1,'card endpoint must match the actual API response');
  }
  visual.dataBinding={actualAPI:true,connections:connections.length,modelIDsAndEndpointsMatched:true};
 }
 await capture('SL-021');
 await page.getByRole('button',{name:/接入模型/}).first().click();
 if(baseline){
  await page.getByLabel('服务地址',{exact:true}).fill(config.modelURL+'/v1');
  await page.getByLabel('模型 ID',{exact:true}).fill('fixture-model');
  await page.getByLabel('新的 API Key',{exact:true}).fill('fixture-browser-model-key');
 }
 await capture('SL-173');
 await close();
 await page.getByRole('button',{name:'编辑配置',exact:true}).first().click();await capture('SL-174');await close();
 await page.getByRole('button',{name:'重新测试',exact:true}).first().click();await capture('SL-175');await close();
 await page.getByRole('button',{name:'停用',exact:true}).first().click();await capture('SL-176');await close();
 await page.getByRole('button',{name:/接入模型/}).first().click();
 await page.getByLabel('服务地址',{exact:true}).fill(config.modelURL+'/v1');
 await page.getByLabel('模型 ID',{exact:true}).fill('fixture-model');
 await page.getByLabel('新的 API Key',{exact:true}).fill('fixture-browser-model-key');
 await proof();
 if(baseline)assert.equal((await context.request.post(config.origin+'/__fixture/model-probe-gate?hold=1')).status(),204);
 const saving=page.waitForResponse(r=>r.url().endsWith('/api/v1/admin/model-connections')&&r.request().method()==='POST');
 let createRequests=0;
 const countCreates=request=>{if(request.url().endsWith('/api/v1/admin/model-connections')&&request.method()==='POST')createRequests++;};
 page.on('request',countCreates);
 await page.getByRole('button',{name:'测试并接入',exact:true}).click();
 await page.getByText('正在检查服务连接、访问凭据、模型 ID、上下文与可用任务…').waitFor();
 await capture('SL-090');
 assert.equal(await page.getByLabel('服务地址',{exact:true}).isDisabled(),true);
 if(baseline){
  await page.keyboard.press('Escape');
  assert.equal(await page.getByRole('dialog').isVisible(),true,'Escape must not dismiss an active test');
  visual.busyEscapeIgnored=true;
 }
 // Loading icons participate in the accessible name; select the real footer
 // control directly so the probe happens while loading, not after timeout.
 if(baseline)await page.locator('.ant-modal-footer button').last().evaluate(e=>e.click());
 await capture('SL-324'); // Repeated submit is prevented while the request is active.
 if(baseline)assert.equal((await context.request.post(config.origin+'/__fixture/model-probe-gate?hold=0')).status(),204);
 assert.equal((await saving).status(),201);
 page.off('request',countCreates);
 assert.equal(createRequests,1,'a repeated submit must not create another request');
 await page.getByText('模型已接入',{exact:true}).waitFor();await capture('SL-091');
 await page.getByRole('button',{name:/完\s*成/}).click();
 await page.getByRole('button',{name:/接入模型/}).first().click();
 await page.getByLabel('服务地址',{exact:true}).fill(config.modelURL+'/v1');
 await page.getByLabel('模型 ID',{exact:true}).fill('fixture-model-replay');
 await page.getByLabel('新的 API Key',{exact:true}).fill('fixture-browser-model-key');
 await page.getByLabel('上下文长度（词元）',{exact:true}).fill('65536');
 await proof();
 await page.getByRole('button',{name:'测试并接入',exact:true}).click();
 await page.getByText('测试未通过，尚未保存本次配置。',{exact:true}).waitFor();await capture('SL-092');
 await close();
 assert.equal(report.errors.length,0);
 const reference=await context.newPage();
 for(const slice of report.slices){
  await reference.goto(`${config.origin}/__reference/slices/${slice.id}/index.html`);
  await reference.waitForFunction(()=>document.documentElement.dataset.sliceReady==='true');
  await reference.evaluate(()=>document.fonts.ready);
  slice.reference=`${slice.id}-reference.png`;
  await reference.screenshot({path:join(config.output,slice.reference),animations:'disabled'});
 }
 report.status='passed_interactions_visual_comparison_required';
 if(baseline){
  visual.passed=visual.states.filter(s=>s.status==='passed').length;
  visual.failed=visual.states.length-visual.passed;
  visual.status=visual.states.length===9&&visual.failed===0?'passed':'failed';
  assert.equal(createHash('sha256').update(await readFile(config.visualBaseline)).digest('hex'),visual.baselineSHA256,'design contract changed during inspection');
  await writeFile(join(config.output,'security-visual-conformance.json'),JSON.stringify(visual,null,2)+'\n');
  assert.equal(visual.status,'passed','security visual design constraints failed; inspect measured checks');
 }
}catch(error){report.status='failed';report.failure=error.message;throw error;}
finally{
 if(baseline){
  visual.passed=visual.states.filter(s=>s.status==='passed').length;
  visual.failed=visual.states.length-visual.passed;
  visual.complete=visual.states.length===9;
  visual.status=visual.complete&&visual.failed===0?'passed':'failed';
  await writeFile(join(config.output,'security-visual-conformance.json'),JSON.stringify(visual,null,2)+'\n');
 }
 await writeFile(join(config.output,'browser.json'),JSON.stringify(report,null,2)+'\n');
 if(pixels)await pixels.finish();
 await context.close();await browser.close();
}
