// Production AppShell + ResourcesPage and independently authored reference.
// APIs are explicit protocol fixtures; this is pixel acceptance only.
import {chromium} from '@playwright/test';
import {createServer} from 'node:http';
import {readFile,mkdir,writeFile,readdir,stat} from 'node:fs/promises';
import {join,resolve,extname} from 'node:path';
import {createHash} from 'node:crypto';
import assert from 'node:assert/strict';
import {installPageVisualFixture,settlePageVisual} from './page-visual-fixture.mjs';
import {pageVisualFixture as f} from './page-visual-data.mjs';
const output=resolve(process.argv[2]||'../docs/evidence/ui-ownership-pixels-20261202/attempt-01');
await mkdir(output,{recursive:false});
const productDist=resolve(process.env.OPS_OWNERSHIP_PRODUCT_DIST||'dist'),referenceDist='/tmp/ops-ownership-reference-dist';
const originals='/Users/mssc/Documents/Code/ops/ui-handoff/ops-platform-v1.2-20261020';
const roots=['tests/v12/ownership-security-reference','tests/v12/page-visual-reference'];
async function hashes(){const out={};for(const root of roots){for(const file of (await readdir(root)).sort()){const path=join(root,file);if((await stat(path)).isFile())out[path]=createHash('sha256').update(await readFile(path)).digest('hex');}}out['tests/v12/page-visual-data.mjs']=createHash('sha256').update(await readFile('tests/v12/page-visual-data.mjs')).digest('hex');return out;}
const mime={'.html':'text/html','.js':'application/javascript','.css':'text/css','.svg':'image/svg+xml','.png':'image/png','.json':'application/json'};
const server=createServer(async(req,res)=>{try{const url=new URL(req.url,'http://localhost');let path;if(url.pathname.startsWith('/__ownership_reference/'))path=join(referenceDist,url.pathname.slice('/__ownership_reference/'.length)||'index.html');else if(url.pathname.startsWith('/__original/'))path=join(originals,url.pathname.slice('/__original/'.length));else{path=join(productDist,url.pathname);try{if(!(await stat(path)).isFile())path=join(productDist,'index.html');}catch{path=join(productDist,'index.html');}}res.setHeader('Content-Type',mime[extname(path)]||'application/octet-stream');res.end(await readFile(path));}catch{res.statusCode=404;res.end('Not found');}});
await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve));const base='http://127.0.0.1:'+server.address().port;
const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true,args:['--force-color-profile=srgb','--disable-partial-raster']});
const context=await browser.newContext({viewport:{width:1440,height:960},deviceScaleFactor:1,locale:'zh-CN',timezoneId:'Asia/Shanghai',colorScheme:'light'});
const report={baselineVersion:'ownership-security-visual-baseline/1.0.3',captureProtocol:'capture-protocol-v1.json',scope:'actual production AppShell and ResourcesPage; explicit visual API protocol fixture; not live acceptance',states:[],referenceIntegrity:{before:await hashes()},repeatCaptureIdentical:true,negativeChecks:[],originalComparisons:[],requests:[],unhandled:[],errors:[]};
const json=data=>({data,requestId:'visual-protocol-fixture'});
const resources={...json([f.root,...f.neighbors]),meta:{nextCursor:null,freshness:'fresh',collectedAt:f.identity.observedAt,partial:false,warnings:[],degradedSources:[],summary:{total:5,filterOptions:{kinds:['Pod','Deployment','Node','Service','EndpointSlice'],namespaces:['commerce'],clusterScoped:true}}}};
async function prepare(page){return installPageVisualFixture(page,{displayName:'视觉验收账号',clusters:f.clusters,handler:async({method,path})=>{
 if(method!=='GET')return {status:501,json:{error:{code:'VISUAL_WRITE_FORBIDDEN',message:'No writes accepted in pixel fixture'}}};
 if(path==='/api/v1/resources')return {json:resources};
 if(path==='/api/v1/business-services')return {json:{...json([f.service]),meta:{nextCursor:null}}};
 if(path==='/api/v1/business-services/member-candidates')return {json:{...json([f.owner]),meta:{nextCursor:null}}};
 if(path==='/api/v1/business-services/'+f.service.serviceId)return {json:json(f.service)};
 if(path==='/api/v1/incidents')return {json:{...json([f.incident]),meta:{nextCursor:null}}};
 }});}
async function settle(page,state){await page.addStyleTag({content:'.v12-main,.ant-modal,.ant-modal-container,.ant-modal-mask{will-change:transform}'});await settlePageVisual(page);await page.waitForTimeout(500);await page.locator(state==='SL-341'||state==='SL-343'||state==='SL-434'?'.ant-modal-close':'.ant-drawer-close').last().focus();for(const selector of ['.ant-modal-body','.ant-drawer-body'])await page.locator(selector).evaluateAll(elements=>elements.forEach(e=>e.scrollTop=0));await page.mouse.move(0,0);await page.waitForTimeout(100);}
async function capture(page,name){await page.screenshot({path:join(output,name),animations:'disabled'});return name;}
const scrollContainers=[['document','document'],['page-main','.v12-main'],['page-shell','.v12-main-shell'],['drawer-body','.ant-drawer-body'],['drawer-content','.ant-drawer-content'],['modal-body','.ant-modal-body']];
async function scrollMetrics(page,selector){return page.evaluate(selector=>{
 const elements=selector==='document'?[document.scrollingElement]:[...document.querySelectorAll(selector)];
 return elements.filter(Boolean).map(e=>({scrollHeight:e.scrollHeight,clientHeight:e.clientHeight,scrollTop:e.scrollTop,overflowY:getComputedStyle(e).overflowY,overflow:e.scrollHeight>e.clientHeight+1}));
},selector);}
async function scrollPosition(page,selector,bottom){await page.evaluate(({selector,bottom})=>{
 const elements=selector==='document'?[document.scrollingElement]:[...document.querySelectorAll(selector)];
 for(const e of elements)if(e)e.scrollTop=bottom?e.scrollHeight:0;
},{selector,bottom});}
async function resetScroll(page){for(const [,selector]of scrollContainers)await scrollPosition(page,selector,false);await page.waitForTimeout(50);}

try{
 for(const id of (process.env.OPS_OWNERSHIP_STATES?.split(',')||['SL-124','SL-341','SL-342','SL-343','SL-434'])){
  const page=await context.newPage(),reference=await context.newPage();
  page.on('pageerror',error=>report.errors.push(id+': '+error.message));reference.on('pageerror',error=>report.errors.push('reference '+id+': '+error.message));
  const fixture=await prepare(page);
  await page.goto(base+'/resources?clusterUid=prod-east');await page.getByRole('button',{name:'服务与责任归属',exact:true}).click();await page.getByText('交易网关 / 生产',{exact:true}).waitFor();
  if(id==='SL-341'||id==='SL-434'){await page.getByRole('button',{name:'编辑归属',exact:true}).click();await page.getByLabel('服务名称',{exact:true}).waitFor();await page.waitForTimeout(300);}
  if(id==='SL-343'){await page.getByRole('button',{name:'登记服务',exact:true}).click();await page.getByLabel('服务名称',{exact:true}).waitFor();}
  if(id==='SL-342'){await page.getByRole('button',{name:'相关故障',exact:true}).click();await page.getByRole('link',{name:f.incident.incidentId,exact:true}).waitFor();}
  if(id==='SL-434'){await page.getByRole('button',{name:'保存归属',exact:true}).click();await page.getByText('请核对范围并勾选确认。',{exact:true}).waitFor();}
  await reference.route('**/api/**',route=>{report.errors.push('Reference attempted product API');return route.abort();});
  await reference.goto(base+'/__ownership_reference/?state='+id);await reference.getByText(id==='SL-342'?'服务相关故障':'服务与资源归属',{exact:true}).waitFor();
  await settle(page,id);await settle(reference,id);
  const product=await capture(page,id+'-product.png'),expected=await capture(reference,id+'-reference.png');
  if(id==='SL-124')for(const [side,name] of [[page,'product'],[reference,'reference']])await writeFile(join(output,name+'-background.json'),JSON.stringify(await side.locator('.v12-ownership-catalog .v12-catalog-toolbar,.v12-ownership-catalog .v12-catalog-toolbar *,.v12-ownership-catalog .v12-catalog-advanced,.v12-ownership-catalog .v12-catalog-advanced summary,.v12-ownership-catalog .v12-catalog-observation,.v12-ownership-catalog .v12-catalog-observation *').evaluateAll(elements=>elements.filter(e=>e.getBoundingClientRect().height).map(e=>({tag:e.tagName,classes:e.className,text:e.textContent.slice(0,80),rect:e.getBoundingClientRect().toJSON(),style:Object.fromEntries(['fontSize','lineHeight','margin','padding','borderColor','backgroundColor','color','display','fontWeight'].map(key=>[key,getComputedStyle(e)[key]]))}))),null,2)+'\n');
  const repeatCapture={};
  for(const [side,name]of [[page,'product'],[reference,'reference']]){
   const first=await side.screenshot({animations:'disabled'}),second=await side.screenshot({animations:'disabled'});
   repeatCapture[name]=first.equals(second);report.repeatCaptureIdentical&&=repeatCapture[name];
  }
  const record={id,product,reference:expected,repeatCapture,supplements:[]};
  if(id==='SL-124')for(const [side,name] of [[page,'product'],[reference,'reference']])await writeFile(join(output,name+'-geometry.json'),JSON.stringify(await side.locator('.v12-ownership-catalog .ant-table tr').evaluateAll(rows=>rows.map(row=>({rect:row.getBoundingClientRect().toJSON(),cells:[...row.children].map(cell=>({text:cell.textContent,rect:cell.getBoundingClientRect().toJSON(),style:Object.fromEntries(['fontSize','lineHeight','padding','overflowWrap','minWidth','color','verticalAlign'].map(key=>[key,getComputedStyle(cell)[key]]))}))}))),null,2)+'\n');
  if(id==='SL-124')for(const [side,name]of [[page,'product'],[reference,'reference']])await writeFile(join(output,name+'-pagination.json'),JSON.stringify(await side.locator('.pagination').evaluate(e=>({text:e.textContent,html:e.innerHTML,style:getComputedStyle(e).cssText,spanStyle:Object.fromEntries(['font','letterSpacing','wordSpacing','lineHeight'].map(k=>[k,getComputedStyle(e.firstElementChild)[k]])),nodes:[...e.firstElementChild.childNodes].map(n=>{const r=document.createRange();r.selectNodeContents(n);return {text:n.textContent,rect:r.getBoundingClientRect().toJSON()}})})),null,2));
  record.scrollContainers=[];
  for(const [name,selector]of scrollContainers){
   const productMetrics=await scrollMetrics(page,selector),referenceMetrics=await scrollMetrics(reference,selector);
   assert.equal(productMetrics.length,referenceMetrics.length,'Different scroll container count: '+id+'/'+name);
   const overflow=[...productMetrics,...referenceMetrics].some(m=>m.overflow);
   record.scrollContainers.push({name,selector,product:productMetrics,reference:referenceMetrics,supplementCaptured:overflow});
   if(overflow){
    for(const side of [page,reference]){await resetScroll(side);await scrollPosition(side,selector,true);await side.waitForTimeout(100);}
    const product=await capture(page,id+'-'+name+'-bottom-product.png'),expected=await capture(reference,id+'-'+name+'-bottom-reference.png');
    record.supplements.push({product,reference:expected,container:name,productAtBottom:await scrollMetrics(page,selector),referenceAtBottom:await scrollMetrics(reference,selector)});
   }
  }
  await resetScroll(page);await resetScroll(reference);
  if(id==='SL-124'){
   await capture(reference,'negative-reference-before-mutation.png');
   await page.addStyleTag({content:'.v12-ownership-layer .ant-drawer-header{border-bottom-color:#ff0000!important}'});
   await capture(page,'negative-product-header.png');await capture(reference,'negative-reference-unchanged.png');report.negativeChecks.push({name:'product-only drawer border mutation',product:'negative-product-header.png',reference:'negative-reference-unchanged.png',goldenReference:'negative-reference-before-mutation.png'});
  }
  const original=await context.newPage();await original.goto(base+'/__original/slices/'+id+'/index.html');await original.waitForFunction(()=>document.documentElement.dataset.sliceReady==='true');await settlePageVisual(original);await capture(original,id+'-original-prototype.png');report.originalComparisons.push({id,product,reference:id+'-original-prototype.png',status:'diagnostic_not_promoted'});await original.close();
  report.states.push(record);report.requests.push(...fixture.requests);report.unhandled.push(...fixture.unhandled);await page.close();await reference.close();
 }
 report.referenceIntegrity.after=await hashes();assert.deepEqual(report.referenceIntegrity.before,report.referenceIntegrity.after);assert.deepEqual(report.errors,[]);assert.deepEqual(report.unhandled,[]);report.status='captured';
}catch(error){report.status='failed';report.failure=error.message;throw error;}finally{await writeFile(join(output,'pixel-captures.json'),JSON.stringify(report,null,2)+'\n');await browser.close();server.close();}
