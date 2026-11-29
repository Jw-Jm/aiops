import { readFile, writeFile } from 'node:fs/promises';
import { createHash } from 'node:crypto';
import assert from 'node:assert/strict';
import { join } from 'node:path';

export async function openPixelReference(context, config) {
  const root = new URL('./model-security-reference/', import.meta.url);
  const baseline = JSON.parse(await readFile(new URL('pixel-baseline.json', root), 'utf8'));
  async function verifySources() {
    for (const [name, expected] of Object.entries(baseline.sources)) {
      assert.equal(createHash('sha256').update(await readFile(new URL(name, root))).digest('hex'), expected, `Frozen reference changed: ${name}`);
    }
  }
  await verifySources();
  const reference = await context.newPage();
  const referenceAPIRequests=[];
  const referenceErrors=[];
  reference.on('pageerror',error=>referenceErrors.push(error.message));
  reference.on('request',request=>{if(new URL(request.url()).pathname.startsWith('/api/'))referenceAPIRequests.push(request.url());});
  const report = {kind:'independent-security-reference-capture',baselineVersion:baseline.version,sources:baseline.sources,fullFrame:true,masks:[],tolerance:0,fixtureInputs:{existing:config.existingModelURL,endpoint:config.modelURL},states:[]};
  async function settle(page, id) {
    await page.evaluate(()=>{
      if(!document.getElementById('pixel-capture-compositor')){
        const style=document.createElement('style');style.id='pixel-capture-compositor';
        style.textContent='.v12-main,.ant-modal,.ant-modal-container,.ant-modal-mask{will-change:transform}';document.head.append(style);
      }
    });
    await page.waitForTimeout(300);
    await page.mouse.move(0, 0);
    if(['SL-090','SL-324'].includes(id))await page.keyboard.press('Tab');
    await page.evaluate(async ({id}) => {
      await document.fonts.ready;
      await Promise.all(document.getAnimations().filter(a=>a.effect?.getTiming().iterations!==Infinity).map(a=>a.finished.catch(()=>{})));
      const close=document.querySelector('.ant-modal-close');
      if(close && !close.disabled)close.focus({preventScroll:true});
      else if(close)document.querySelector('[role=dialog]').focus({preventScroll:true});
      else if(document.activeElement instanceof HTMLElement)document.activeElement.blur();
      const body=document.querySelector('.ant-modal-body');
      if(body)body.scrollTop=0;
      window.scrollTo(0,0);
    }, {id});
    await page.waitForTimeout(300);
    await page.evaluate(()=>Promise.all(document.getAnimations().filter(a=>a.effect?.getTiming().iterations!==Infinity).map(a=>a.finished.catch(()=>{}))));
  }
  return {
    async capture(page, id) {
      const query = new URLSearchParams({state:id,existing:config.existingModelURL+'/v1',endpoint:config.modelURL+'/v1'});
      if(['SL-091','SL-092'].includes(id))await page.waitForFunction(()=>document.querySelectorAll('.v12-model-card').length===3);
      await reference.goto(config.origin+'/__security_reference/index.html?'+query);
      if(id!=='SL-021')await reference.getByRole('dialog').waitFor();
      else await reference.getByRole('heading',{name:'模型服务',exact:true}).waitFor();
      await settle(reference,id);
      await settle(page,id);
      const actual=id+'-product.png', expected=id+'-security-reference.png';
      await reference.screenshot({path:join(config.output,expected),animations:'disabled'});
      await page.screenshot({path:join(config.output,actual),animations:'disabled'});
      const diagnostics=async target=>target.evaluate(()=>Object.fromEntries(['.ant-modal-container','.ant-modal-content','.ant-modal-header','.ant-modal-body','.ant-modal-footer','.v12-layer-form','.v12-field','.v12-page-head','.v12-model-grid','button','.ant-input','.ant-input-number','[role=dialog]','.v12-surface'].map(selector=>[selector,[...document.querySelectorAll(selector)].map(e=>{const r=e.getBoundingClientRect();const s=getComputedStyle(e);return {x:r.x,y:r.y,width:r.width,height:r.height,font:s.font,lineHeight:s.lineHeight,display:s.display,margin:s.margin,padding:s.padding,background:s.background,border:s.border,borderRadius:s.borderRadius,transform:s.transform,opacity:s.opacity,boxShadow:s.boxShadow};})])));
      const record={id,product:actual,reference:expected,supplements:[],geometry:{product:await diagnostics(page),reference:await diagnostics(reference)}};
      // The scroll area contains security controls; verify both ends rather
      // than accepting an uninspected MFA area below the primary screenshot.
      const overflow=await reference.locator('.ant-modal-body').evaluateAll(nodes=>nodes.some(n=>n.scrollHeight>n.clientHeight+1));
      if(overflow){
        for(const side of [reference,page])await side.locator('.ant-modal-body').evaluate(e=>e.scrollTop=e.scrollHeight);
        const product=id+'-bottom-product.png', ref=id+'-bottom-security-reference.png';
        await reference.screenshot({path:join(config.output,ref),animations:'disabled'});
        await page.screenshot({path:join(config.output,product),animations:'disabled'});
        record.supplements.push({product,reference:ref});
      }
      if(id==='SL-021'){
        const original=await page.screenshot({animations:'disabled'});
        const repeat=await page.screenshot({animations:'disabled'});
        assert.deepEqual(repeat,original,'Capture is not deterministic');
        const mutation=await page.addStyleTag({content:'.v12-card-head{border-bottom-color:#ff0000!important}'});
        await page.screenshot({path:join(config.output,'negative-product-css-mutation.png'),animations:'disabled'});
        await mutation.evaluate(e=>e.remove());
        await reference.screenshot({path:join(config.output,'negative-reference-unchanged.png'),animations:'disabled'});
        report.repeatCaptureIdentical=true;
      }
      report.states.push(record);
      await writeFile(join(config.output,'pixel-captures.json'),JSON.stringify(report,null,2)+'\n');
    },
    async finish(){await verifySources();assert.equal(referenceAPIRequests.length,0,'Independent reference must not call product APIs');assert.deepEqual(referenceErrors,[],'Independent reference has runtime errors');report.referenceAPIRequests=0;await writeFile(join(config.output,'pixel-captures.json'),JSON.stringify(report,null,2)+'\n');await reference.close();}
  };
}
