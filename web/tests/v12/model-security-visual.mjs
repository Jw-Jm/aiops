// Read-only inspection against the authored design contract. Expectations are
// never learned from screenshots or from current product computed styles.
export async function inspectSecurityVisual(page, baseline, id) {
  const state=baseline.states.find(s=>s.id===id);
  if(!state)throw new Error('Unknown security visual state: '+id);
  const snapshot=await page.evaluate(({rules,state})=>{
    const visible=e=>!!e&&e.getBoundingClientRect().width>0&&e.getBoundingClientRect().height>0&&getComputedStyle(e).visibility!=='hidden';
    const rect=e=>{if(!e)return null;const r=e.getBoundingClientRect();return {x:r.x,y:r.y,width:r.width,height:r.height};};
    const field=label=>{const l=[...document.querySelectorAll('label')].find(l=>l.textContent.trim()===label);return l?document.getElementById(l.htmlFor):null;};
    const info=e=>({present:visible(e),type:e?.getAttribute('type'),disabled:!!e?.disabled});
    const normalize=s=>s.replace(/\s/g,'');
    const primary=state.primary?[...document.querySelectorAll('button')].find(e=>visible(e)&&normalize(e.textContent)===state.primary):null;
    const panel=[...document.querySelectorAll('.ant-modal-container, .ant-modal-content')].find(visible);
    const panelRect=rect(panel);
    const body=document.body.innerText;
    const tags=[...document.querySelectorAll('.v12-model-card .v12-tag')].map(e=>e.textContent.trim());
    return {
      canvas:{width:innerWidth,height:innerHeight,scale:devicePixelRatio},
      styles:rules.map(rule=>({id:rule.id,nodes:[...document.querySelectorAll(rule.selector)].filter(visible).map(e=>Object.fromEntries(Object.keys(rule.properties).map(k=>[k,getComputedStyle(e)[k]])))})),
      dialogs:[...document.querySelectorAll('[role="dialog"]')].filter(visible).length,
      panel:panelRect,title:document.querySelector('.ant-modal-title')?.textContent.trim(),
      overflow:panel?[...panel.querySelectorAll('input,button,.ant-select,.ant-input-number')].filter(e=>visible(e)&&(e.getBoundingClientRect().left<panelRect.x-.5||e.getBoundingClientRect().right>panelRect.x+panelRect.width+.5)).length:0,
      password:info(field('验证密码')),totp:info(field('验证动态码')),
      verificationAction:[...document.querySelectorAll('button')].some(e=>visible(e)&&e.getAttribute('aria-label')==='验证本次操作'),
      nestedForms:document.querySelectorAll('form form').length,
      fields:Object.fromEntries(['服务地址','模型 ID','访问凭据','上下文长度（词元）'].map(label=>[label,info(field(label))])),
      apiKey:info(field('新的 API Key')),
      busyFields:Object.fromEntries(['modal-f-endpoint','modal-f-name','modal-f-apiKey','modal-f-context'].map(id=>[id,info(document.getElementById(id))])),
      closeDisabled:!!document.querySelector('.ant-modal-close')?.disabled,
      primaryDisabled:primary?primary.disabled:null,
      connected:tags.filter(t=>t==='已连接').length,notAdmitted:tags.filter(t=>t==='未准入').length,
      cardColumns:getComputedStyle(document.querySelector('.v12-model-grid')).gridTemplateColumns.split(' ').length,
      savedNotAdmitted:body.includes('连接已保存；完成运行准入后才能用于新任务。'),
      failureNotSaved:body.includes('测试未通过，尚未保存本次配置。'),
      credentialLeaked:body.includes('fixture-browser-model-key')||body.includes('fixture-browser-existing-key'),
      animationsSettled:document.getAnimations().every(a=>a.playState!=='running'||a.effect?.getTiming().iterations===Infinity)
    };
  },{rules:baseline.styleRules,state});
  const checks=[];
  const check=(name,passed,actual,expected)=>checks.push({name,passed,actual,expected});
  check('canvas',snapshot.canvas.width===1440&&snapshot.canvas.height===960&&snapshot.canvas.scale===1,snapshot.canvas,baseline.canvas);
  check('animations-settled',snapshot.animationsSettled,snapshot.animationsSettled,true);
  for(const rule of baseline.styleRules){
    if(rule.scope==='page'&&state.kind!=='page'||rule.scope==='modal'&&state.kind!=='modal'||rule.scope==='form'&&!state.form)continue;
    const nodes=snapshot.styles.find(s=>s.id===rule.id).nodes;
    check(rule.id+'.present',nodes.length>0,nodes.length,'at least one visible target');
    for(const [key,expected] of Object.entries(rule.properties))check(rule.id+'.'+key,nodes.length>0&&nodes.every(n=>n[key]===expected),nodes.map(n=>n[key]),expected);
  }
  check('dialog-count',snapshot.dialogs===(state.kind==='modal'?1:0),snapshot.dialogs,state.kind==='modal'?1:0);
  if(state.kind==='modal'){
    const box=snapshot.panel,t=baseline.geometryToleranceCSSPixels;
    check('modal-width',!!box&&Math.abs(box.width-660)<=t,box?.width,660);
    check('modal-horizontal-center',!!box&&Math.abs(box.x+box.width/2-720)<=t,box?box.x+box.width/2:null,720);
    check('modal-vertical-center',!!box&&Math.abs(box.y+box.height/2-480)<=t,box?box.y+box.height/2:null,480);
    check('modal-viewport-bound',!!box&&box.height<=960*.88+t&&box.y>=0&&box.y+box.height<=960,box,'height <= 88vh; no clipping');
    check('modal-title',snapshot.title===state.title,snapshot.title,state.title);
    check('no-horizontal-overflow',snapshot.overflow===0,snapshot.overflow,0);
  }
  check('verification-visibility',snapshot.password.present===state.verification&&snapshot.totp.present===state.verification,{password:snapshot.password.present,totp:snapshot.totp.present},state.verification);
  if(state.verification){check('password-masked',snapshot.password.type==='password',snapshot.password.type,'password');check('verification-action',snapshot.verificationAction,snapshot.verificationAction,true);}
  check('no-nested-forms',snapshot.nestedForms===0,snapshot.nestedForms,0);
  if(state.form){
    for(const [label,info]of Object.entries(snapshot.fields))check('field.'+label,info.present,info.present,true);
    if(snapshot.apiKey.present)check('api-key-masked',snapshot.apiKey.type==='password',snapshot.apiKey.type,'password');
    if(state.busy){
      for(const [id,info]of Object.entries(snapshot.busyFields))check('busy.'+id,info.disabled,info.disabled,true);
      check('busy-close-disabled',snapshot.closeDisabled,snapshot.closeDisabled,true);
    }
  }
  if(state.primaryDisabled!==undefined)check('primary-requires-verification',snapshot.primaryDisabled===state.primaryDisabled,snapshot.primaryDisabled,state.primaryDisabled);
  if(id==='SL-021'){check('connection-separate-from-admission',snapshot.connected===2&&snapshot.notAdmitted===2,{connected:snapshot.connected,notAdmitted:snapshot.notAdmitted},{connected:2,notAdmitted:2});check('two-card-columns',snapshot.cardColumns===2,snapshot.cardColumns,2);}
  if(id==='SL-091')check('saved-not-admitted',snapshot.savedNotAdmitted,snapshot.savedNotAdmitted,true);
  if(id==='SL-092')check('failure-not-saved',snapshot.failureNotSaved,snapshot.failureNotSaved,true);
  check('no-credential-text',!snapshot.credentialLeaked,snapshot.credentialLeaked,false);
  return {id,baselineVersion:baseline.version,status:checks.every(c=>c.passed)?'passed':'failed',checks};
}
