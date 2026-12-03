// Real production UI with an explicit protocol fixture; no live execution.
import {chromium} from '@playwright/test';
import {createServer} from 'node:http';
import {readFile,writeFile} from 'node:fs/promises';
import {resolve,join,extname} from 'node:path';
import assert from 'node:assert/strict';
import {installPageVisualFixture,pageVisualFixture as f} from './page-visual-fixture.mjs';
const root=resolve(new URL('../../..',import.meta.url).pathname),dist=join(root,'web/dist');
const server=createServer(async(req,res)=>{try{let path=join(dist,new URL(req.url,'http://fixture').pathname);let bytes;try{bytes=await readFile(path)}catch{path=join(dist,'index.html');bytes=await readFile(path)}res.setHeader('Content-Type',{'.html':'text/html','.js':'application/javascript','.css':'text/css','.svg':'image/svg+xml'}[extname(path)]||'application/octet-stream');res.end(bytes)}catch{res.statusCode=404;res.end()}});
await new Promise(r=>server.listen(0,'127.0.0.1',r));
const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true});
const page=await browser.newPage();page.setDefaultTimeout(10000);
const template={tenantId:f.identity.tenantId,templateId:'019b0000-0000-7000-8000-000000000901',clusterUid:f.identity.clusterUid,name:'预览回归模板',kind:'logs',namespace:f.root.namespace,latestVersion:2,status:'published',revision:2,parameters:[],createdBy:'visual',createdAt:f.identity.observedAt,updatedAt:f.identity.observedAt};
let sent;const errors=[];page.on('pageerror',e=>errors.push(e.message));
const fixture=await installPageVisualFixture(page,{handler:({method,path,body})=>{
 if(method==='GET'&&path==='/api/v1/command-executions')return{json:{data:[],meta:{},requestId:'preview-protocol'}};
 if(method==='GET'&&path==='/api/v1/job-templates')return{json:{data:[template],meta:{},requestId:'preview-protocol'}};
 if(method==='GET'&&path==='/api/v1/resources')return{json:{data:[f.root],meta:{},requestId:'preview-protocol'}};
 if(method==='POST'&&path==='/api/v1/job-templates/'+template.templateId+'/previews'){
  sent=body;assert.equal(body.version,2);assert.deepEqual(body.target,{namespace:f.root.namespace,name:f.root.name});assert.deepEqual(body.params,{name:f.root.name,lines:120});
  return{json:{data:{schemaVersion:'job-template-preview/v1',templateId:template.templateId,version:2,status:'published',target:{canonicalId:f.root.canonicalId,name:f.root.name,namespace:f.root.namespace,clusterUid:f.identity.clusterUid},scope:{cluster:f.identity.clusterUid,namespace:f.root.namespace},params:body.params,command:`kubectl logs ${f.root.name} -n ${f.root.namespace} --tail 120`,risk:{operationRisk:'medium',dataRisk:'D1',requiresStepUp:true},executesNothing:true},requestId:'preview-protocol'}};
 }
}});
try{
 await page.goto('http://127.0.0.1:'+server.address().port+'/jobs/commands?clusterUid='+f.identity.clusterUid);
 await page.getByRole('button',{name:'受控作业模板',exact:true}).click();
 await page.getByRole('button',{name:'使用模板',exact:true}).click();
 await page.locator('.ant-modal [role="combobox"]').click();
 await page.getByText(f.root.name,{exact:true}).last().click();
 await page.getByRole('spinbutton').fill('120');
 await page.getByRole('checkbox',{name:'已核对目标、范围和变更内容，确认仅生成命令预览',exact:true}).check();
 await page.getByRole('button',{name:'生成命令预览',exact:true}).click();
 await page.getByText('模板预览不会自动成为待执行命令。',{exact:true}).waitFor();
 assert.ok(sent);assert.equal(fixture.unhandled.length,0);assert.deepEqual(errors,[]);assert.equal(fixture.requests.filter(r=>r.method!=='GET').length,1);
 await writeFile(process.argv[2]||join(root,'docs/evidence/three-task-review-fixes-20261203/template-browser.json'),JSON.stringify({status:'passed',boundary:'Production browser UI with declared API fixture; not live execution or authentication acceptance',sentVersion:sent.version,targetBoundToCommand:true,literalParameterNamePresent:true,noExecutionRequest:true,errors,unhandled:fixture.unhandled},null,2)+'\n');
}finally{await browser.close();await new Promise(r=>server.close(r))}
