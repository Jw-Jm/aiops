// Real Foundation/native session/PG; observation rows seeded for display states.
import {chromium} from '@playwright/test';
import {readFile,mkdir,writeFile} from 'node:fs/promises';
import {join} from 'node:path';
import {createHmac} from 'node:crypto';
import assert from 'node:assert/strict';
const c=JSON.parse(await readFile(process.argv[2],'utf8'));
await mkdir(c.output); // Refuse to overwrite previous attempts.
const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true});
const context=await browser.newContext({ignoreHTTPSErrors:true,viewport:{width:1440,height:960},locale:'zh-CN',timezoneId:'Asia/Shanghai'});
await context.addCookies([{name:c.cookieName,value:c.cookieValue,url:c.origin,secure:true,httpOnly:true,sameSite:'Strict'}]);
const page=await context.newPage();page.setDefaultTimeout(15000);
const report={scope:'real-native-credential-states-and-rotation-with-seeded-observations',visual:'not_verified',productionDeployment:false,tlsQualification:false,checks:[],errors:[]};
page.on('pageerror',e=>report.errors.push(e.message));
const snap=async name=>{await page.screenshot({path:join(c.output,name+'.png'),animations:'disabled'});};
const base32=s=>{const a='ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';let bits='';for(const ch of s.replace(/=+$/,'').toUpperCase())bits+=a.indexOf(ch).toString(2).padStart(5,'0');const out=Buffer.alloc(bits.length>>3);for(let i=0;i<out.length;i++)out[i]=parseInt(bits.slice(i*8,i*8+8),2);return out;};
const totp=(secret,offset=0)=>{const buf=Buffer.alloc(8);buf.writeBigUInt64BE(BigInt(Math.floor(Date.now()/30000)+offset));const h=createHmac('sha1',base32(secret)).update(buf).digest();const o=h[19]&15;return String(((h[o]<<24|h[o+1]<<16|h[o+2]<<8|h[o+3])>>>0)%1e6).padStart(6,'0');};
const row=key=>page.getByRole('row').filter({hasText:key});
try{
 await page.goto(c.origin+'/access/sources');
 await row('browser-vm').waitFor();
 await row('browser-vm').getByText('运行凭据与登记引用一致').waitFor();
 await row('browser-vm').getByText(/登记凭据修订 1 · 运行生效修订 1/).waitFor();
 await row('browser-vm').getByText(/材料摘要 sha256:/).waitFor();
 await row('browser-legacy').getByText('凭据文件未声明绑定').waitFor();
 await row('browser-unreadable').getByText('运行凭据文件不可用').waitFor();
 await row('sp05').getByText('轮换已登记，运行材料待生效').waitFor();
 await snap('01-initial-states');report.checks.push('effective/undeclared/unavailable/pending rows rendered from real attach queries');
 await row('browser-vm').getByRole('button',{name:'browser-vm',exact:true}).click();
 await page.getByText('来源变更影响范围').waitFor();await snap('02-selected');
 await page.getByLabel('待验证来源操作',{exact:true}).click();
 await page.locator('.ant-select-dropdown:visible').locator('[title="轮换凭据引用"]').click();
 const rotate=page.getByRole('button',{name:'登记凭据轮换',exact:true});
 assert.equal(await rotate.isDisabled(),true);
 await page.getByLabel('新凭据引用 openbao://',{exact:true}).fill('not-a-reference');
 assert.equal(await rotate.isDisabled(),true);
 await page.getByLabel('新凭据引用 openbao://',{exact:true}).fill(c.rotatedRef);
 await snap('03-rotate-form');report.checks.push('rotate disabled without a valid openbao reference');
 for(let offset=0;offset<3;offset++){
   await page.getByLabel('验证密码',{exact:true}).fill(c.password);
   await page.getByLabel('验证动态码',{exact:true}).fill(totp(c.totpSecret,offset));
   await page.getByRole('button',{name:'验证本次操作',exact:true}).click();
   try{await page.waitForFunction(()=>!document.querySelector('button[aria-label="验证本次操作"]')?.getAttribute('aria-busy')?.includes('true'),{timeout:5000});}catch{}
   if(await rotate.isEnabled())break;
   await page.getByText(/验证未通过|挑战已失效/).first().waitFor({timeout:3000}).catch(()=>{});
 }
 assert.equal(await rotate.isEnabled(),true);
 const rotated=page.waitForResponse(r=>r.url().includes('/rotate-credential')&&r.request().method()==='POST');
 await rotate.click();
 const response=await rotated;assert.equal(response.status(),200);
 await page.getByText('凭据轮换已登记（凭据修订 2），尚未生效').waitFor();
 await row('browser-vm').getByText('轮换已登记，运行材料待生效').waitFor();
 await row('browser-vm').getByText(/登记凭据修订 2 · 运行生效修订 1/).waitFor();
 await row('browser-vm').getByText(/新凭据尚未生效，采集在此期间保持停止/).waitFor();
 await snap('04-recorded-not-effective');report.checks.push('rotated row shows recorded revision 2 vs runtime revision 1 without claiming effect');
 await page.reload();
 await row('browser-vm').getByText('轮换已登记，运行材料待生效').waitFor();
 report.checks.push('pending state persists across full reload');
 assert.equal(report.errors.length,0);report.status='passed_interactions_visual_not_verified';
}catch(e){report.status='failed';report.failure=e.message;await snap('failure');throw e;}
finally{await writeFile(join(c.output,'report.json'),JSON.stringify(report,null,2)+'\n');await browser.close();}
