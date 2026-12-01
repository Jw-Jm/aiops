// Real Foundation/native session/PG for ownership, findings and incidents;
// only the resource metadata envelope is a declared fixture, as in the ownership round.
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
const report={scope:'real-native-detail-ownership-events-workbench-with-fixture-resource-metadata',visual:'not_verified',productionDeployment:false,tlsQualification:false,checks:[],errors:[]};
page.on('pageerror',e=>report.errors.push(e.message));
const now=new Date().toISOString();
const entity=(id,uid)=>({canonicalId:id,tenantId:c.tenantId,domain:'k8s',scope:c.clusterUid,apiGroup:'core',kind:'Pod',stableId:uid,name:'fixture-'+uid,namespace:'apps',labels:{},attributes:{},sourceRefs:['fixture'],firstObservedAt:now,lastObservedAt:now});
const uidFor=id=>id===c.bareId?'uid-detail-bare':'uid-detail-owned';
await page.route('**/api/v1/resources?**',route=>{const id=new URL(route.request().url()).searchParams.get('canonicalIds');route.fulfill({json:{data:[entity(id,uidFor(id))],meta:{partial:true,freshness:'unknown',warnings:['Fixture metadata; live collection not qualified'],nextCursor:null,summaries:{}}}});});
await page.route('**/api/v1/resources/by-canonical-id**',route=>{const id=new URL(route.request().url()).searchParams.get('canonicalId');route.fulfill({json:{data:{schemaVersion:'resource-graph/v2',nodes:[entity(id,uidFor(id))],edges:[],graphRevision:7,collectedAt:now,freshness:'unknown',partial:true,warnings:['Fixture metadata; live collection not qualified'],degradedSources:[],observationSources:[]}}});});
const snap=async name=>{await page.screenshot({path:join(c.output,name+'.png'),animations:'disabled'});};
const detail=id=>c.origin+'/resources/detail?clusterUid='+c.clusterUid+'&canonicalId='+encodeURIComponent(id);
try{
 await page.goto(detail(c.ownedId));
 await page.getByText('业务服务与负责人').waitFor();
 await page.getByText(`${c.serviceName} / 生产 · ${c.teamName} / ${c.ownerName}`,{exact:true}).waitFor();
 await page.getByText('当前资源未关联业务服务').count().then(n=>assert.equal(n,0));
 await snap('01-detail-ownership-summary');report.checks.push('detail summary shows the real service ownership for this canonical id');
 await page.getByRole('button',{name:'服务与责任归属',exact:true}).click();
 await page.getByText('服务与资源归属').first().waitFor();
 await page.locator('.ant-drawer').getByText(`${c.serviceName} / 生产`,{exact:true}).waitFor();
 await page.locator('.ant-drawer').getByText(`${c.teamName} / ${c.ownerName}`,{exact:true}).waitFor();
 await snap('02-drawer-agreement');report.checks.push('drawer opened from detail agrees with the summary through the same backend read');
 await page.goto(detail(c.ownedId)+'&tab=events');
 await page.getByRole('region',{name:'关联告警'}).getByText(/detail-fixture/).waitFor();
 await page.getByRole('region',{name:'关联故障'}).getByRole('link',{name:c.incidentId,exact:true}).waitFor();
 await snap('03-related-events');report.checks.push('related finding symptom and incident id come from real canonical-scoped reads');
 await page.goto(detail(c.ownedId)+'&tab=observations');
 await page.getByRole('button',{name:'进入日志查询',exact:true}).waitFor();
 for(const name of ['进入指标查询','进入网络统计']){
   const link=page.getByRole('link').filter({has:page.getByRole('button',{name,exact:true})});
   await link.waitFor();
   const href=await link.getAttribute('href');
   assert.ok(href.includes('canonicalId='+encodeURIComponent(c.ownedId)),name+' lost the identity');
 }
 await page.getByRole('button',{name:'进入日志查询',exact:true}).click();
 await page.waitForURL(u=>new URL(u).searchParams.get('canonicalId')===c.ownedId&&new URL(u).pathname.endsWith('/observe/logs'));
 await snap('04-workbench-identity');report.checks.push('all workbench entries carry clusterUid and canonical identity');
 await page.goto(detail(c.bareId));
 await page.getByText('当前资源未关联业务服务',{exact:true}).waitFor();
 await page.goto(detail(c.bareId)+'&tab=events');
 await page.getByRole('region',{name:'关联告警'}).getByText('当前筛选范围没有正式数据').waitFor();
 await page.getByRole('region',{name:'关联故障'}).getByText('当前筛选范围没有正式数据').waitFor();
 await snap('05-bare-resource-empty-states');report.checks.push('bare resource keeps honest empty ownership and event states');
 assert.equal(report.errors.length,0);report.status='passed_interactions_visual_not_verified';
}catch(e){report.status='failed';report.failure=e.message;await snap('failure');throw e;}
finally{await writeFile(join(c.output,'report.json'),JSON.stringify(report,null,2)+'\n');await browser.close();}
