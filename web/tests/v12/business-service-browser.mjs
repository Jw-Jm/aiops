// Real Foundation/native identity/PG; only graph catalog metadata is a fixture.
import {chromium} from '@playwright/test';
import {readFile,mkdir,writeFile} from 'node:fs/promises';
import {join} from 'node:path';
import assert from 'node:assert/strict';
const c=JSON.parse(await readFile(process.argv[2],'utf8'));
await mkdir(c.output); // Refuse to overwrite previous attempts.
const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true});
const context=await browser.newContext({ignoreHTTPSErrors:true,viewport:{width:1440,height:960},locale:'zh-CN',timezoneId:'Asia/Shanghai'});
await context.addCookies([{name:c.cookieName,value:c.cookieValue,url:c.origin,secure:true,httpOnly:true,sameSite:'Strict'}]);
const page=await context.newPage();page.setDefaultTimeout(15000);
const report={scope:'real-native-ownership-and-incidents-with-fixture-graph-metadata',visual:'not_verified',productionDeployment:false,tlsQualification:false,checks:[],errors:[]};
page.on('pageerror',e=>report.errors.push(e.message));
const entity={canonicalId:c.canonicalId,tenantId:c.tenantId,domain:'k8s',scope:c.clusterUid,apiGroup:'core',kind:'Pod',stableId:'uid-original',name:'same-name',namespace:'apps',labels:{},attributes:{},sourceRefs:['fixture'],firstObservedAt:new Date().toISOString(),lastObservedAt:new Date().toISOString()};
await page.route('**/api/v1/resources?**',route=>route.fulfill({json:{data:[entity],meta:{partial:true,freshness:'unknown',warnings:['Fixture metadata; live collection not qualified'],nextCursor:null,summary:{total:1,filterOptions:{}}}}}));
const snap=async name=>{await page.screenshot({path:join(c.output,name+'.png'),animations:'disabled'});};
const open=async()=>{await page.getByRole('button',{name:'服务与责任归属',exact:true}).click();await page.getByRole('button',{name:'登记服务',exact:true}).waitFor();};
const row=()=>page.getByRole('row').filter({hasText:'浏览器验收服务'});
const choose=async(label,value)=>{await page.getByLabel(label,{exact:true}).click();await page.locator('.ant-select-dropdown:visible').locator('[title='+JSON.stringify(value)+']').click();await page.getByLabel('服务名称',{exact:true}).click();};
let requests=[];
try{
 await page.goto(c.origin+'/resources?clusterUid='+c.clusterUid);
 await open();await page.getByText('payments / production',{exact:true}).waitFor();await snap('01-ownership');
 await page.getByRole('button',{name:'登记服务',exact:true}).click();
 await page.getByRole('button',{name:'保存归属',exact:true}).click();
 await page.getByText('请填写服务、环境、责任团队和有效资源/负责人，并核对变更。',{exact:true}).waitFor();
 await snap('02-validation');
 await page.getByLabel('服务名称',{exact:true}).fill('浏览器验收服务');
 await page.getByLabel('环境',{exact:true}).fill('测试');
 await page.getByLabel('责任团队',{exact:true}).fill('浏览器平台组');
 await choose('关联资源',c.canonicalId);await choose('负责人',c.ownerId);
 await page.getByRole('checkbox',{name:'已核对目标、范围和变更内容。'}).check();
 await snap('03-registration');
 const created=page.waitForResponse(r=>r.url().endsWith('/api/v1/business-services')&&r.request().method()==='POST');
 await page.getByRole('button',{name:'保存归属',exact:true}).click();
 const response=await created;assert.equal(response.status(),201);const service=(await response.json()).data;
 await row().waitFor();await page.reload();await open();await row().waitFor();report.checks.push('actual create persists across full reload');
 await row().getByRole('button',{name:'编辑归属',exact:true}).click();
 await page.getByLabel('责任团队',{exact:true}).fill('浏览器新团队');
 await page.getByRole('checkbox',{name:'已核对目标、范围和变更内容。'}).check();
 await snap('04-edit');
 let lost=false;
 await page.route('**/api/v1/business-services/'+service.serviceId,async route=>{
  if(route.request().method()!=='PATCH'){await route.continue();return;}
  requests.push({key:route.request().headers()['idempotency-key'],body:route.request().postData()});
  if(!lost){lost=true;const committed=await route.fetch();assert.equal(committed.status(),200);await route.abort('failed');}
  else await route.continue();
 });
 await page.getByRole('button',{name:'保存归属',exact:true}).click();
 await page.getByRole('button',{name:'核对保存结果',exact:true}).waitFor();
 assert.equal(await page.getByLabel('责任团队',{exact:true}).isDisabled(),true);await snap('05-uncertain-save');
 await page.getByRole('button',{name:'核对保存结果',exact:true}).click();
 await row().getByText(/浏览器新团队/).waitFor();
 assert.equal(requests.length,2);assert.ok(requests[0].key);assert.deepEqual(requests[0],requests[1]);report.checks.push('lost successful PATCH replayed with identical key/body; fields locked');
 await row().getByRole('button',{name:'相关故障',exact:true}).click();
 for(const id of c.incidentIds)await page.getByRole('link',{name:id,exact:true}).waitFor();
 await snap('06-related-incidents');report.checks.push('related incident IDs match actual persisted records');
 assert.equal(report.errors.length,0);report.status='passed_interactions_visual_not_verified';
}catch(e){report.status='failed';report.failure=e.message;await snap('failure');throw e;}
finally{await writeFile(join(c.output,'report.json'),JSON.stringify(report,null,2)+'\n');await browser.close();}
