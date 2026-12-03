import {chromium} from '@playwright/test';
import {writeFile} from 'node:fs/promises';
import assert from 'node:assert/strict';
import {pageVisualFixture as f,installPageVisualFixture,settlePageVisual} from './page-visual-fixture.mjs';
import {detailVisualResponse} from './detail-visual-api.mjs';
const base=process.argv[2]||'http://127.0.0.1:18381',output=process.argv[3];
const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true});
const context=await browser.newContext({viewport:{width:1440,height:960},locale:'zh-CN',timezoneId:'Asia/Shanghai'}),page=await context.newPage();page.setDefaultTimeout(15000);
let denied=false;const errors=[],checks=[];page.on('pageerror',e=>errors.push(e.message));
const fixture=await installPageVisualFixture(page,{handler:info=>denied&&info.path==='/api/v1/resources'?{status:403,json:{error:{code:'FORBIDDEN',message:'visual scope revoked',retryable:false},requestId:'visual-fixture'}}:detailVisualResponse(info)});
const report={boundary:'Actual production page interactions under a declared visual API protocol fixture; not native backend authentication/authorization or live acceptance.',checks,status:'running'};
try{
 const url=tab=>base+'/resources/detail?'+new URLSearchParams({clusterUid:f.identity.clusterUid,canonicalId:f.root.canonicalId,tab});
 await page.goto(url('relations'));const svg=page.locator('.v12-detail-svg svg'),drawing=svg.locator(':scope > g');await svg.waitFor();await settlePageVisual(page);
 assert.equal(await svg.getByRole('button').count(),5);assert.equal(await page.locator('.v12-detail-svg path').count(),4);
 await page.getByRole('button',{name:'放大关系图',exact:true}).click();assert.match(await drawing.getAttribute('transform'),/scale\(1\.2\)/);await page.getByRole('button',{name:'重置',exact:true}).click();assert.equal(await drawing.getAttribute('transform'),'translate(0,0) scale(1)');
 const box=await svg.boundingBox();await page.mouse.move(box.x+30,box.y+40);await page.mouse.down();await page.mouse.move(box.x+60,box.y+60);await page.mouse.up();assert.notEqual(await drawing.getAttribute('transform'),'translate(0,0) scale(1)');await page.getByRole('button',{name:'重置',exact:true}).click();assert.equal(await drawing.getAttribute('transform'),'translate(0,0) scale(1)');checks.push('SVG shows all five identities and four edges; zoom, pan and reset keep deterministic geometry');
 const neighbor=f.neighbors.find(n=>n.kind==='Node');await svg.getByRole('button',{name:`查看 ${neighbor.kind} / ${neighbor.name}`,exact:true}).focus();await page.keyboard.press('Enter');const entry=page.getByRole('link',{name:'进入资源详情',exact:true});await entry.waitFor();assert.equal(await entry.getAttribute('href'),'/resources/detail?'+new URLSearchParams({clusterUid:f.identity.clusterUid,canonicalId:neighbor.canonicalId}));
 report.drawer=await page.locator('.ant-drawer-body').evaluate(e=>({clientWidth:e.clientWidth,clientHeight:e.clientHeight,scrollWidth:e.scrollWidth,scrollHeight:e.scrollHeight}));checks.push('Keyboard node activation performs the exact-neighbor detail read and preserves canonical ID/cluster in the full-detail link');
 await page.keyboard.press('Escape');await entry.waitFor({state:'hidden'});
 await page.getByRole('tab',{name:'指标与证据',exact:true}).click();for(const [name,path]of[['指标查询','metrics'],['日志查询','logs'],['网络统计','network']]){const a=page.getByRole('link',{name:'进入'+name,exact:true});await a.waitFor();assert.equal(await a.getAttribute('href'),'/observe/'+path+'?'+new URLSearchParams({clusterUid:f.identity.clusterUid,canonicalId:f.root.canonicalId}));}checks.push('All three workspace links carry the exact current canonical ID and cluster');
 await page.goto(url('summary'));await page.getByRole('heading',{name:f.root.name,exact:true}).waitFor();denied=true;await page.getByRole('button',{name:'刷新资源',exact:true}).click();await page.getByText('没有此范围的访问权限',{exact:true}).waitFor();assert.equal(await page.getByRole('heading',{name:f.root.name,exact:true}).count(),0);assert.equal(await page.getByRole('link',{name:'AI 排查',exact:true}).count(),0);checks.push('Denied root refresh removes cached identity and AI actions instead of exposing an old resource');
 assert.deepEqual(errors,[]);assert.deepEqual(fixture.unhandled,[]);report.status='passed';
}catch(e){report.status='failed';report.failure=e.message;throw e}finally{report.errors=errors;report.unhandled=fixture.unhandled;await writeFile(output,JSON.stringify(report,null,2)+'\n');await browser.close()}
