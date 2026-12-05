// Production router + explicit protocol fixtures against frozen independent references.
import {chromium} from '@playwright/test';
import {createServer} from 'node:http';
import {readFile,mkdir,writeFile} from 'node:fs/promises';
import {join,resolve,extname} from 'node:path';
import {createHash} from 'node:crypto';
import assert from 'node:assert/strict';
import {installPageVisualFixture,pageVisualFixture as f} from './page-visual-fixture.mjs';
const root=resolve(new URL('../../..',import.meta.url).pathname),output=resolve(process.argv[2]);await mkdir(output,{recursive:false});
const family=process.argv[3]||'templates';assert.ok(['templates','events','notifications','incidents'].includes(family));
const ref=join(root,'web/tests/v12/'+family+'-security-reference'),shared=join(root,'web/tests/v12/page-visual-reference'),original=resolve(root,'../ui-handoff/ops-platform-v1.2-20261020');
const lock=JSON.parse(await readFile(join(ref,'reference-lock.json'),'utf8')),baseline=JSON.parse(await readFile(join(ref,'baseline.json'),'utf8')),shell=JSON.parse(await readFile(join(shared,'baseline.json'),'utf8'));
const files=[join(ref,'reference-lock.json'),...Object.keys(lock.sha256).map(n=>join(ref,n)),join(shared,'baseline.json'),...Object.keys(shell.sourceSHA256).map(n=>join(shared,n)),...Object.keys(baseline.originalSourceSHA256).map(n=>join(original,n))];
const hashes=async()=>Object.fromEntries(await Promise.all(files.map(async p=>[p,createHash('sha256').update(await readFile(p)).digest('hex')]))),before=await hashes();
for(const [n,h] of Object.entries(lock.sha256))assert.equal(before[join(ref,n)],h);
for(const [n,h] of Object.entries(shell.sourceSHA256))assert.equal(before[join(shared,n)],h);
for(const [n,h] of Object.entries(baseline.originalSourceSHA256))assert.equal(before[join(original,n)],h);
const historyData=family==='incidents'?JSON.parse(await readFile(join(ref,'history-data.json'),'utf8')):[];
const server=createServer(async(req,res)=>{try{const path=new URL(req.url,'http://fixture').pathname;const stream=historyData.find(row=>path==='/api/v1/investigations/'+row.running.jobId+'/events');if(stream&&req.method==='GET'){res.writeHead(200,{'Content-Type':'text/event-stream','Cache-Control':'no-cache'});for(const event of stream.events)res.write('id: visual-cursor-'+event.eventId+'\nevent: '+event.eventType+'\ndata: '+JSON.stringify(event)+'\n\n');const heartbeat=setInterval(()=>res.write(': heartbeat\n\n'),1000);req.on('close',()=>clearInterval(heartbeat));return;}let file=path.startsWith('/__'+family+'_reference/')?join('/tmp/ops-'+family+'-reference-dist',path.slice(('/__'+family+'_reference/').length)||'index.html'):path.startsWith('/__original/')?join(original,path.slice('/__original/'.length)):join(root,'web/dist',path);let body;try{body=await readFile(file)}catch{file=join(root,'web/dist/index.html');body=await readFile(file)}res.setHeader('Content-Type',{'.html':'text/html','.js':'application/javascript','.css':'text/css','.svg':'image/svg+xml','.png':'image/png'}[extname(file)]||'application/octet-stream');res.end(body)}catch{res.statusCode=404;res.end()}});
await new Promise(r=>server.listen(0,'127.0.0.1',r));const base='http://127.0.0.1:'+server.address().port;
const args=['--disable-lcd-text','--force-color-profile=srgb','--disable-gpu','--disable-partial-raster','--run-all-compositor-stages-before-draw','--num-raster-threads=1','--disable-threaded-scrolling'];
let browser,ctx;
async function isolateState(){browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true,args});ctx=await browser.newContext({viewport:{width:1440,height:960},deviceScaleFactor:1,locale:'zh-CN',timezoneId:'Asia/Shanghai',colorScheme:'light'});
await ctx.addInitScript(({epoch})=>{const NativeDate=Date;globalThis.Date=new Proxy(NativeDate,{construct(target,args,newTarget){return Reflect.construct(target,args.length?args:[epoch],newTarget)},apply(){return new NativeDate(epoch).toString()},get(target,key,receiver){return key==='now'?()=>epoch:Reflect.get(target,key,receiver)}})},{epoch:Date.parse(f.identity.observedAt)});
}
const report={baselineVersion:family+'-security-visual-baseline/'+baseline.version,states:[],referenceIntegrity:{before},repeatCaptureIdentical:false,negativeChecks:[],errors:[],requests:[],stabilityChecks:[],captureProtocol:{stateIsolation:'Fresh browser process/context for every state; grayscale text rasterization fixed for both sides',fixtureClock:f.identity.observedAt,args,viewport:[1440,960],DPR:1,locale:'zh-CN',timezone:'Asia/Shanghai',masks:[],tolerance:0,compositorSurfaces:['.v12-sider','.v12-header','.v12-main','.ant-modal','.ant-modal-container','.ant-modal-mask','.ant-drawer-content','.ant-drawer .ant-btn','.ant-drawer .v12-note'],viewportPreparation:'Both sides invalidate viewport tiles by height 961 then restore exact 1440x960, then two fixed bottom/top warmup cycles before capture; software raster; identical compositor hints; first same-side stable pair without looking at cross-side differences.'},boundary:'Visual protocol only, not actual authorization/API/persistence/live acceptance.'};
const selectors=['html','.v12-main','.v12-main-shell','.ant-modal-body','.ant-drawer-body','.ant-drawer-content'];
async function scroll(side,bottom){await side.evaluate(({selectors,bottom})=>{const nodes=new Set(selectors.flatMap(s=>[...document.querySelectorAll(s)]));nodes.add(document.scrollingElement);for(const n of nodes)if(n)n.scrollTop=bottom?n.scrollHeight:0},{selectors,bottom});await side.waitForTimeout(80)}
async function metrics(side){return side.evaluate(selectors=>selectors.flatMap(s=>[...document.querySelectorAll(s)].map(n=>({selector:s,scrollHeight:n.scrollHeight,clientHeight:n.clientHeight,scrollWidth:n.scrollWidth,clientWidth:n.clientWidth,overflow:n.scrollHeight>n.clientHeight+1}))),selectors)}
async function capture(side,name){await side.bringToFront();await side.mouse.move(0,0);await side.evaluate(async()=>{if(!document.getElementById('pixel-compositor')){const n=document.createElement('style');n.id='pixel-compositor';n.textContent='.v12-sider,.v12-header,.v12-main,.ant-modal,.ant-modal-container,.ant-modal-mask,.ant-drawer-content,.ant-drawer .ant-btn,.ant-drawer .v12-note{will-change:transform}';document.head.append(n)}await document.fonts.ready;await Promise.race([Promise.all(document.getAnimations().filter(a=>a.playState==='running'&&Number.isFinite(a.effect?.getComputedTiming().endTime)).map(a=>a.finished.catch(()=>{}))),new Promise(r=>setTimeout(r,1000))]);document.activeElement?.blur?.()});await side.waitForTimeout(300);let prev=await side.screenshot({animations:'disabled'});for(let i=1;i<=6;i++){await side.waitForTimeout(100);const now=await side.screenshot({animations:'disabled'});if(prev.equals(now)){await writeFile(join(output,name),now);report.stabilityChecks.push({name,attempts:i,identical:true});return;}await writeFile(join(output,name.replace('.png','-unsettled-'+i+'.png')),prev);prev=now;}throw Error('Capture unstable: '+name)}
const notificationData=family==='notifications'?JSON.parse(await readFile(join(ref,'data.json'),'utf8')):null;
const notificationContract=family==='notifications'?JSON.parse(await readFile(join(ref,'contract.json'),'utf8')):null;
const eventData=['events','incidents'].includes(family)?JSON.parse(await readFile(join(ref,'data.json'),'utf8')):null;
const historyModes={"SL-076":[0,"history-running"],"SL-077":[0,"history-completed"],"SL-078":[0,"history-completed-detail"],"SL-313":[0,"history-running-detail"],"SL-403":[1,"history-completed-detail"],"SL-410":[2,"history-completed-detail"],"SL-430":[0,"history-stop"]};
const auditData=family==='incidents'?JSON.parse(await readFile(join(ref,'audit-data.json'),'utf8')):null;
const intakeModes={"SL-261": [0, "intake"], "SL-272": [1, "intake"], "SL-283": [2, "intake"], "SL-310": [0, "intake-create"], "SL-400": [1, "intake-create"], "SL-407": [2, "intake-create"], "SL-428": [0, "intake-blocked"], "SL-458": [0, "intake-node"]};
const intakeCapabilities=family==='incidents'?JSON.parse(await readFile(join(ref,'intake-capabilities.json'),'utf8')):null;
const actionModes={"SL-254":[0,"action"],"SL-265":[1,"action"],"SL-276":[2,"action"]};
const graphModes={"SL-312": [0, "graph"], "SL-402": [1, "graph"], "SL-409": [2, "graph"], "SL-429": [0, "graph-detail"], "SL-454": [1, "graph-detail"], "SL-455": [2, "graph-detail"]};
const rcaModes={"SL-311":[0,"rca"],"SL-401":[1,"rca"],"SL-408":[2,"rca"]};
const rcaData=family==='incidents'?JSON.parse(await readFile(join(ref,'rca-data.json'),'utf8')):null;
const regionModes={"SL-253": [0, "evidence"], "SL-264": [1, "evidence"], "SL-275": [2, "evidence"], "SL-255": [0, "timeline"], "SL-266": [1, "timeline"], "SL-277": [2, "timeline"], "SL-314": [0, "evidence-detail"], "SL-411": [2, "evidence-detail"]};
const findingModes={"SL-260": [0, "finding"], "SL-397": [0, "finding-timeline"], "SL-398": [0, "finding-raw"], "SL-399": [0, "finding-associate"], "SL-271": [1, "finding"], "SL-404": [1, "finding-timeline"], "SL-405": [1, "finding-raw"], "SL-406": [1, "finding-associate"], "SL-282": [2, "finding"], "SL-412": [2, "finding-timeline"], "SL-413": [2, "finding-raw"], "SL-414": [2, "finding-associate"]};
const incidentModes={"SL-251": [0, "case"], "SL-252": [0, "state"], "SL-256": [0, "comment"], "SL-257": [0, "task"], "SL-258": [0, "claimed"], "SL-259": [0, "assign"], "SL-262": [1, "case"], "SL-263": [1, "state"], "SL-267": [1, "comment"], "SL-268": [1, "task"], "SL-269": [1, "claimed"], "SL-270": [1, "assign"], "SL-273": [2, "case"], "SL-274": [2, "state"], "SL-278": [2, "comment"], "SL-279": [2, "task"], "SL-280": [2, "claimed"], "SL-281": [2, "assign"], "SL-394": [0, "state-invalid"], "SL-396": [0, "comment-invalid"]};
const incidentIndex={'SL-044':0,'SL-045':1,'SL-046':2};
function incidentState(id){const [index,mode]=({"SL-395":[0,"audit"]})[id]||historyModes[id]||intakeModes[id]||actionModes[id]||graphModes[id]||rcaModes[id]||regionModes[id]||findingModes[id]||incidentModes[id]||[incidentIndex[id],'overview'];const incident={...eventData.incidents[index]};if(mode==='rca'||mode.startsWith('graph')||mode==='intake-node'){incident.currentRcaRevision=1;if(index===2)incident.revision=2;}if(['assign','claimed'].includes(mode))incident.assigneeSubject='native:'+f.identity.userId;return {incident,mode};}
const template={tenantId:f.identity.tenantId,templateId:'019b0000-0000-7000-8000-000000000901',clusterUid:f.identity.clusterUid,name:'查看指定容器日志',kind:'logs',namespace:'commerce',latestVersion:2,status:'published',revision:2,parameters:[],createdBy:'visual',createdAt:f.identity.observedAt,updatedAt:f.identity.observedAt};
const selectedStates=process.argv[4]?process.argv[4].split(','):baseline.states;assert.ok(selectedStates.length&&selectedStates.every(id=>baseline.states.includes(id)));report.declaredStates=baseline.states;report.selectedStates=selectedStates;
let activeCapture;
try{for(const id of selectedStates){
 await isolateState();
 const page=await ctx.newPage(),expected=await ctx.newPage(),raw=await ctx.newPage();page.setDefaultTimeout(15000);for(const p of [page,expected])p.on('pageerror',e=>report.errors.push({id,message:e.message}));
 const fixture=await installPageVisualFixture(page,{roles:family==='incidents'&&incidentState(id).mode.startsWith('intake')?['operator']:undefined,handler:({method,path,url,request})=>{
  if(family==='notifications'&&method==='GET'){
   const lists={'/api/v1/admin/notification-channels':'channels','/api/v1/admin/notification-routes':'routes','/api/v1/admin/notification-deliveries':'deliveries','/api/v1/admin/silences':'silences','/api/v1/admin/alert-rule-links':'ruleLinks','/api/v1/admin/notification-suppressions':'suppressions','/api/v1/business-services':'services'};
   if(lists[path])return{json:{data:notificationData[lists[path]],meta:{nextCursor:null},requestId:'visual'}};
  }
  if(family==='incidents'&&method==='GET'){
   if(path==='/api/v1/assistant/capabilities'){const disabled=incidentState(id).mode==='intake-blocked'&&new URL(request.frame().url()).pathname==='/assistant';return{json:{data:{...intakeCapabilities,enabled:!disabled,taskKinds:disabled?[]:intakeCapabilities.taskKinds},requestId:'visual'}};}
   if(path==='/api/v1/assistant/conversations')return{json:{data:[],meta:{},requestId:'visual'}};
   const configuration=incidentState(id),historyEntry=historyData[eventData.incidents.findIndex(row=>row.incidentId===configuration.incident.incidentId)],runningHistory=['history-running','history-running-detail','history-stop'].includes(configuration.mode);
   if(path.endsWith('/investigations'))return{json:{data:configuration.mode.startsWith('history')?[runningHistory?historyEntry.running:historyEntry.completed]:[],meta:{},requestId:'visual'}};
   if(path==='/api/v1/investigations/'+historyEntry.running.jobId)return{json:{data:runningHistory?historyEntry.running:historyEntry.completed,requestId:'visual'}};
   if(path==='/api/v1/investigations/'+historyEntry.running.jobId+'/steps')return{json:{data:runningHistory?historyEntry.runningSteps:historyEntry.completedSteps,meta:{},requestId:'visual'}};
   if(path==='/api/v1/audit-records')return{json:{data:[auditData],meta:{chainVerification:'unverified',chainReason:'Controlled visual fixture; archive chain not verified',nextCursor:null},requestId:'visual'}};
   if(path==='/api/v1/audit-records/'+auditData.auditId)return{json:{data:auditData,requestId:'visual'}};
   if(path==='/api/v1/admin/execution-profiles')return{json:{data:[],meta:{},requestId:'visual'}};
   if(path==='/api/v1/incidents')return{json:{data:[],meta:{},requestId:'visual'}};

   const {incident}=incidentState(id),rows=eventData.findings.filter(row=>eventData.findingIncidentLinks[row.findingId]===incident.incidentId);
   if(path==='/api/v1/findings')return{json:{data:rows,meta:{},requestId:'visual'}};
   if(path.startsWith('/api/v1/findings/'))return{json:{data:eventData.findings.find(row=>row.findingId===path.split('/').at(-1)),requestId:'visual'}};
   if(path==='/api/v1/incidents/'+incident.incidentId)return{json:{data:incident,requestId:'visual'}};
   const mode=incidentState(id).mode;
   const currentRCA=rcaData[eventData.incidents.findIndex(row=>row.incidentId===incident.incidentId)];
   if(path.endsWith('/rca'))return{json:{data:currentRCA,requestId:'visual'}};
   if(path.endsWith('/rca/revisions'))return{json:{data:[currentRCA.revision],meta:{},requestId:'visual'}};
   if(path.endsWith('/evidence'))return{json:{data:eventData.evidence.filter(e=>e.resourceCanonicalId===incident.resourceCanonicalId),meta:{},requestId:'visual'}};
   if(path.startsWith('/api/v1/evidence/'))return{json:{data:eventData.evidence.find(e=>e.evidenceId===path.split('/').at(-1)),requestId:'visual'}};
   if(path.endsWith('/timeline')&&mode==='timeline'&&!url.searchParams.has('eventType'))return{json:{data:eventData.timelines[incident.incidentId],meta:{},requestId:'visual'}};
   if(path.endsWith('/timeline')||path.endsWith('/follow-ups')||path==='/api/v1/knowledge/documents')return{json:{data:[],meta:{},requestId:'visual'}};
   if(path==='/api/v1/resources/by-canonical-id'){const resource=eventData.resources.find(row=>row.canonicalId===incident.resourceCanonicalId);return{json:{data:{...f.graph,nodes:[{...f.root,...resource}],edges:[],budgets:{...f.graph.budgets,nodeCount:1,edgeCount:0}},requestId:'visual'}};}
  }
  if(family==='events'&&method==='GET'){
   if(path==='/api/v1/findings')return{json:{data:id==='SL-099'?[]:eventData.findings.filter(r=>r.lifecycleState===(url.searchParams.get('state')||'firing')),meta:{nextCursor:null},requestId:'visual'}};
   if(path.startsWith('/api/v1/findings/'))return{json:{data:eventData.findings.find(r=>r.findingId===path.split('/').at(-1)),requestId:'visual'}};
   if(path==='/api/v1/incidents')return{json:{data:id==='SL-100'?[]:eventData.incidents.filter(r=>!url.searchParams.has('state')||r.state===url.searchParams.get('state')),meta:{nextCursor:null},requestId:'visual'}};
   if(path==='/api/v1/resources')return{json:{data:eventData.resources,meta:{nextCursor:null},requestId:'visual'}};
  }
  if(method==='GET'&&path==='/api/v1/command-executions')return{json:{data:[],meta:{},requestId:'visual'}};
  if(method==='GET'&&path==='/api/v1/job-templates')return{json:{data:[template],meta:{},requestId:'visual'}};
  if(method==='GET'&&path==='/api/v1/resources')return{json:{data:[f.root],meta:{},requestId:'visual'}};
 }});
 activeCapture={page,expected,id,fixture};
 if(family==='incidents'&&incidentState(id).mode.startsWith('history')){const row=historyData[historyModes[id][0]];await page.route(base+'/api/v1/investigations/'+row.running.jobId+'/events',route=>{assert.equal(route.request().method(),'GET');fixture.requests.push({method:'GET',path:new URL(route.request().url()).pathname,query:'',ownedStreamFixture:true});return route.continue();});}
 if(family==='templates'){
 await page.goto(base+'/jobs/commands?clusterUid='+f.identity.clusterUid);await page.getByRole('button',{name:'受控作业模板',exact:true}).click();await page.getByText(template.name,{exact:true}).waitFor();
 if(['SL-357','SL-440'].includes(id))await page.getByRole('button',{name:'使用模板',exact:true}).click();
 if(['SL-358','SL-441'].includes(id))await page.getByRole('button',{name:'修订模板',exact:true}).click();
 if(id==='SL-359')await page.getByRole('button',{name:'新建受控模板',exact:true}).click();
 if(['SL-440','SL-441'].includes(id)){await page.getByRole('button',{name:id==='SL-440'?'生成命令预览':'保存模板',exact:true}).click();await page.getByText('请核对范围并勾选确认。',{exact:true}).waitFor();}
 await expected.goto(base+'/__templates_reference/?state='+id);await expected.getByText('参数化作业模板',{exact:true}).waitFor();
 }else if(family==='events'){
 const incident=['SL-015','SL-100'].includes(id),empty=['SL-099','SL-100'].includes(id);
 await page.goto(base+(incident?'/events/incidents':'/events/alerts')+'?clusterUid='+f.identity.clusterUid+(empty?'&severity=critical'+(incident?'':'&sourceSystem=unmatched'):'')+(id==='SL-154'?'&state=resolved':''));
 await page.getByRole('heading',{name:incident?'故障处理':'故障告警',exact:true}).waitFor();
 if(!empty)await page.locator('.v12-event-table tbody tr').first().waitFor();
 if(['SL-155','SL-354','SL-355'].includes(id)){await page.getByRole('button',{name:'详情',exact:true}).first().click();await page.locator('.ant-drawer .v12-key-values').waitFor();if(id!=='SL-155')await page.getByRole('tab',{name:id==='SL-354'?'状态时间线':'原始数据',exact:true}).click();}
 if(['SL-106','SL-330'].includes(id)){await page.getByRole('button',{name:'关联 / 纠正故障',exact:true}).first().click();await page.getByLabel('关联故障',{exact:true}).waitFor();if(id==='SL-330'){await page.getByRole('button',{name:'保存关联',exact:true}).click();await page.getByText('请核对目标与关联原因并确认。',{exact:true}).waitFor();}}
 await expected.goto(base+'/__events_reference/?state='+id);await expected.getByRole('heading',{name:incident?'故障处理':'故障告警',exact:true}).waitFor();
 }
 if(family==='incidents'){
 const {incident,mode}=incidentState(id);
 await page.goto(base+'/events/incidents/'+incident.incidentId+'?clusterUid='+f.identity.clusterUid);
 await page.getByRole('heading',{name:eventData.findings.find(row=>eventData.findingIncidentLinks[row.findingId]===incident.incidentId).normalizedSymptom,exact:true}).first().waitFor();
 await page.getByRole('heading',{name:'处理进展',exact:true}).waitFor();
 await page.locator('.v12-event-table tbody tr').first().waitFor();
 await page.locator('.ant-skeleton').waitFor({state:'hidden'});
 if(mode.startsWith('intake')){
  if(['intake-create','intake-blocked'].includes(mode)){await page.getByRole('tab',{name:'调查与证据',exact:true}).click();await page.getByRole('tab',{name:'调查记录',exact:true}).click();await page.getByRole('button',{name:'开始智能调查',exact:true}).click();}
  else if(mode==='intake-node'){await page.getByRole('button',{name:'查看资源关系',exact:true}).click();await page.getByRole('button',{name:'查看 '+eventData.resources.find(row=>row.canonicalId===incident.resourceCanonicalId).name,exact:true}).click();await page.getByRole('link',{name:'发起排查',exact:true}).click();}
  else await page.getByRole('link',{name:'带上下文询问 AI',exact:true}).click();
  await page.getByRole('heading',{name:'AI 问数与故障排查',exact:true}).waitFor();await page.getByRole('button',{name:'创建会话',exact:true}).waitFor();await page.locator('.ant-skeleton').waitFor({state:'hidden'});
  assert.equal(new URL(page.url()).searchParams.get(mode==='intake-node'?'canonicalId':'incidentId'),mode==='intake-node'?incident.resourceCanonicalId:incident.incidentId);
 }
 if(mode==='audit'){await page.getByRole('tab',{name:'时间线与记录',exact:true}).click();await page.getByRole('button',{name:'操作审计',exact:true}).click();await page.getByRole('button',{name:'评估实际命令风险',exact:true}).click();await page.locator('.v12-audit-layer .ant-drawer-title').waitFor();}
 if(mode.startsWith('history')){await page.getByRole('tab',{name:'调查与证据',exact:true}).click();await page.getByRole('tab',{name:'调查记录',exact:true}).click();await page.getByRole('button',{name:/故障版本/}).waitFor();if(mode.endsWith('detail')||mode==='history-stop'){await page.getByRole('button',{name:/故障版本/}).click();await page.getByRole('heading',{name:'最终结果',exact:true}).waitFor();if(mode==='history-running-detail'||mode==='history-stop')await page.getByText('实时更新：实时连接正常',{exact:true}).waitFor();if(mode==='history-stop'){await page.getByRole('button',{name:'取消调查',exact:true}).click();await page.getByRole('dialog',{name:'停止调查？',exact:true}).waitFor();}}}
 if(mode==='action'){await page.getByRole('tab',{name:'人工处置与验证',exact:true}).click();await page.getByRole('textbox',{name:'实际 Bash 命令',exact:true}).waitFor();await page.getByRole('button',{name:'2 · 评估实际命令风险',exact:true}).waitFor();}
 if(mode.startsWith('graph')){await page.getByRole('tab',{name:'调查与证据',exact:true}).click();await page.getByRole('tab',{name:'关联关系',exact:true}).click();await page.getByRole('img',{name:'当前集群资源关系图，点击节点查看详情',exact:true}).waitFor();if(mode==='graph-detail'){await page.getByRole('button',{name:'查看 '+eventData.resources.find(row=>row.canonicalId===incident.resourceCanonicalId).name,exact:true}).click();await page.locator('.v12-graph-layer .details-content').waitFor();}}
 if(mode==='rca'){await page.getByRole('tab',{name:'调查与证据',exact:true}).click();await page.getByRole('tab',{name:'根本原因分析',exact:true}).click();await page.getByRole('heading',{name:'证据核对结果',exact:true}).waitFor();}
 if(mode==='timeline'){await page.getByRole('tab',{name:'时间线与记录',exact:true}).click();await page.getByRole('heading',{name:'时间线与记录',exact:true}).waitFor();await page.locator('.v12-evidence-records .v12-incident-timeline article').first().waitFor();}
 if(mode.startsWith('evidence')){await page.getByRole('tab',{name:'调查与证据',exact:true}).click();await page.getByRole('heading',{name:'故障证据',exact:true}).waitFor();await page.getByRole('button',{name:'查看证据',exact:true}).waitFor();if(mode==='evidence-detail'){await page.getByRole('button',{name:'查看证据',exact:true}).click();await page.locator('#evidence-detail').waitFor();}}
 if(mode.startsWith('finding')){await page.getByRole('button',{name:'告警详情',exact:true}).first().click();await page.locator('.ant-drawer .v12-key-values').waitFor();if(mode==='finding-timeline'||mode==='finding-raw')await page.getByRole('tab',{name:mode==='finding-timeline'?'状态时间线':'原始数据',exact:true}).click();if(mode==='finding-associate'){await page.getByRole('button',{name:'关联 / 纠正故障',exact:true}).click();await page.getByLabel('关联故障',{exact:true}).waitFor();}}
 const action={case:'整理为案例',state:'更新处理状态','state-invalid':'更新处理状态',comment:'记录意见 / 影响','comment-invalid':'记录意见 / 影响',task:'添加复盘待办',assign:'分派 / 转交'}[mode];if(action)await page.getByRole('button',{name:action,exact:true}).click();
 if(mode.endsWith('-invalid')){await page.getByRole('button',{name:mode.startsWith('state')?'保存状态':'保存记录',exact:true}).click();await page.locator('[role=alert]').waitFor();}
 await expected.goto(base+'/__incidents_reference/?state='+id);if(mode.startsWith('intake'))for(const side of [page,expected])await side.locator('.v12-nav-group').filter({has:side.locator('.v12-nav-summary',{hasText:'事件响应'})}).evaluate(n=>n.open=true);await (mode==='audit'?expected.locator('.v12-audit-layer .ant-drawer-title'):expected.getByRole('heading',{name:mode.startsWith('history')?'调查记录':mode.startsWith('intake')?'AI 问数与故障排查':mode==='action'?'输入实际命令':mode.startsWith('graph')?'关联关系':mode==='rca'?'根本原因分析':mode==='timeline'?'时间线与记录':mode.startsWith('evidence')?'故障证据':'故障摘要',exact:true})).waitFor();
 }
 if(family==='notifications'){
 const mode=notificationContract.states[id],section=mode.startsWith('rule')?'rules':mode.startsWith('silence')?'silences':'channels';
 await page.goto(base+'/events/alerts?clusterUid='+f.identity.clusterUid+'&section='+section);
 await page.getByRole('heading',{name:'故障告警',exact:true}).waitFor();
 if(section==='rules')await page.getByText(notificationData.ruleLinks[0].ruleIdentity,{exact:true}).waitFor();
 if(section==='silences')await page.getByRole('heading',{name:'尚无静默窗口',exact:true}).waitFor();
 if(section==='channels')await page.getByText(notificationData.channels[0].name,{exact:true}).waitFor();
 const action=({'rule-create':'关联告警规则','rule-invalid':'关联告警规则','rule-detail':'详情 / 编辑','rule-toggle':'停用','silence-create':'新建静默窗口','silence-invalid':'新建静默窗口','channel-create':'添加通道','channel-invalid':'添加通道','channel-edit':'编辑','test':'测试投递','test-invalid':'测试投递','route-create':'新建路由','route-invalid':'新建路由'})[mode];
 if(action)await page.getByRole('button',{name:action,exact:true}).click();
 if(mode.endsWith('-invalid')){
  if(mode==='test-invalid'){await page.getByRole('button',{name:'验证本次操作',exact:true}).click();await page.locator('.ant-form-item-explain-error').first().waitFor();}
  else{const form=notificationContract.forms[mode.replace('-invalid','-create')];await page.getByRole('button',{name:form.action,exact:true}).click();await page.getByText(form.invalid,{exact:true}).waitFor();}
 }
 await expected.goto(base+'/__notifications_reference/?state='+id);await expected.getByRole('heading',{name:'故障告警',exact:true}).waitFor();
 }
 for(const side of [page,expected]){await side.setViewportSize({width:1440,height:961});await side.setViewportSize({width:1440,height:960});for(let cycle=0;cycle<2;cycle++){await scroll(side,true);await scroll(side,false)}}
 const geometry=side=>side.evaluate(()=>['.v12-page-head','.v12-command-card','.v12-command-filters','.v12-command-empty','.pagination','.v12-footer'].map(s=>({selector:s,rect:document.querySelector(s)?.getBoundingClientRect().toJSON()})));await writeFile(join(output,id+'-host-geometry.json'),JSON.stringify({product:await geometry(page),reference:await geometry(expected)},null,2));
 const product=id+'-product.png',reference=id+'-reference.png';await capture(page,product);await capture(expected,reference);const dimensions={product:await metrics(page),reference:await metrics(expected)},supplements=[];
 if([...dimensions.product,...dimensions.reference].some(n=>n.overflow)){for(const p of [page,expected])await scroll(p,true);const a=id+'-bottom-product.png',b=id+'-bottom-reference.png';await capture(page,a);await capture(expected,b);supplements.push({product:a,reference:b});for(const p of [page,expected])await scroll(p,false)}
 if(report.states.length===0){await capture(page,'repeat-product.png');assert.ok((await readFile(join(output,product))).equals(await readFile(join(output,'repeat-product.png'))));report.repeatCaptureIdentical=true;const style=await page.addStyleTag({content:'.v12-template-table th,.v12-event-table th,.v12-notification-card th,.v12-evidence-head h2,.v12-page-head h1{color:red!important}'});await capture(page,'negative-product.png');await style.evaluate(n=>n.remove());await capture(expected,'negative-reference.png');report.negativeChecks.push({name:'product-only-heading-color',product:'negative-product.png',reference:'negative-reference.png',goldenReference:reference});}
 await raw.goto(base+'/__original/slices/'+id+'/index.html');await capture(raw,id+'-original.png');report.states.push({id,product,reference,supplements,dimensions});report.requests.push(...fixture.requests.map(r=>({id,...r})));assert.deepEqual(fixture.unhandled,[]);assert.equal(fixture.requests.filter(r=>r.method!=='GET').length,0,'visual validation must not submit a write');await page.close();await expected.close();await raw.close();await browser.close();browser=undefined;
}assert.deepEqual(report.errors,[])}catch(e){report.failure=String(e);if(activeCapture&&!activeCapture.page.isClosed()){await activeCapture.page.screenshot({path:join(output,'failure-product.png'),animations:'disabled'});await writeFile(join(output,'failure-state.json'),JSON.stringify({id:activeCapture.id,body:await activeCapture.page.locator('body').innerText(),requests:activeCapture.fixture.requests,unhandled:activeCapture.fixture.unhandled},null,2));}throw e}finally{report.referenceIntegrity.after=await hashes();await writeFile(join(output,'pixel-captures.json'),JSON.stringify(report,null,2)+'\n');if(browser)await browser.close();server.closeAllConnections();await new Promise(r=>server.close(r))}
