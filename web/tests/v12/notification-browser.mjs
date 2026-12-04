import {chromium} from '@playwright/test';
import {readFile,mkdir,writeFile} from 'node:fs/promises';
import {join} from 'node:path';
import {createHmac} from 'node:crypto';
import assert from 'node:assert/strict';
const c=JSON.parse(await readFile(process.argv[2],'utf8'));
await mkdir(c.output);
const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true});
const context=await browser.newContext({ignoreHTTPSErrors:true,viewport:{width:1440,height:960},locale:'zh-CN',timezoneId:'Asia/Shanghai'});
await context.addCookies([{name:c.cookieName,value:c.cookieValue,url:c.origin,secure:true,httpOnly:true,sameSite:'Strict'}]);
const page=await context.newPage();page.setDefaultTimeout(15000);
const report={status:'failed',scope:'real Chrome/native Foundation/isolated SQL and TLS receiver; five verified writes including sealed endpoint replacement',visual:'not_verified',checks:[]};
function code(secret){let bits='';const alphabet='ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';for(const ch of secret.replace(/=+$/,'').toUpperCase())bits+=alphabet.indexOf(ch).toString(2).padStart(5,'0');const key=Buffer.alloc(bits.length>>3);for(let i=0;i<key.length;i++)key[i]=parseInt(bits.slice(i*8,i*8+8),2);const counter=Buffer.alloc(8);counter.writeBigUInt64BE(BigInt(Math.floor(Date.now()/30000)));const h=createHmac('sha1',key).update(counter).digest();const offset=h[19]&15;return String((h.readUInt32BE(offset)&0x7fffffff)%1e6).padStart(6,'0');}
async function submit(label,path,status,method="POST"){
 const group=page.locator(".ant-modal:visible").last();
 const button=group.getByRole('button',{name:label,exact:true});
 await page.waitForTimeout(30000-Date.now()%30000+400);
 await group.getByLabel('验证密码',{exact:true}).fill(c.password);
 await group.getByLabel('验证动态码',{exact:true}).fill(code(c.totpSecret));
 await group.getByRole('button',{name:'验证本次操作',exact:true}).click();
 await button.waitFor();await page.waitForFunction(el=>!el.disabled,await button.elementHandle());
 const wait=page.waitForResponse(r=>new URL(r.url()).pathname===path&&r.request().method()===method);
 await button.click();const response=await wait;assert.equal(response.status(),status);
 const headers=response.request().headers();assert(headers['x-csrf-token']);assert(headers['x-ops-step-up-challenge']);assert(headers['idempotency-key']);
 report.checks.push(label+' accepted with CSRF, step-up and idempotency headers');const result=await response.json();await group.waitFor({state:'hidden'});return result;
}
try{
 await page.goto(c.origin+'/settings/notifications?clusterUid='+encodeURIComponent(c.clusterUid));
 await page.getByRole('button',{name:'添加通道',exact:true}).click();
 await page.getByLabel('通道名称',{exact:true}).fill('browser-receiver');
 await page.getByLabel('通道端点 https://',{exact:true}).fill(c.endpoint);
 const channel=await submit('保存通道','/api/v1/admin/notification-channels',201);
 await page.getByText('browser-receiver',{exact:true}).first().waitFor();
 await page.getByRole('button',{name:'编辑',exact:true}).click();
 assert.equal(await page.getByLabel('新的通道端点 https://',{exact:true}).inputValue(),'');
 await page.getByLabel('新的通道端点 https://',{exact:true}).fill(c.endpoint);
 await submit('保存通道',`/api/v1/admin/notification-channels/${channel.data.channelId}`,200,'PATCH');
 await page.getByRole('button',{name:'测试投递',exact:true}).click();
 const test=await submit('发送受控测试',`/api/v1/admin/notification-channels/${channel.data.channelId}:test`,200);
 assert.equal(test.data.state,'delivered');
 await page.getByRole('button',{name:'重试投递',exact:true}).click();
 await submit('重试投递',`/api/v1/admin/notification-deliveries/${test.data.deliveryId}:retry`,200);
 await page.getByRole('button',{name:'新建路由',exact:true}).click();
 await page.getByLabel('路由业务服务',{exact:true}).selectOption({label:'browser-route-service'});
 await page.getByLabel('路由通道',{exact:true}).selectOption({label:'browser-receiver'});
 await submit('保存路由','/api/v1/admin/notification-routes',201);
 await page.reload();await page.getByText('browser-receiver',{exact:true}).first().waitFor();
 report.status='passed';
}catch(error){report.failure=String(error);throw error;}
finally{await writeFile(join(c.output,'report.json'),JSON.stringify(report,null,2)+'\n');await browser.close();}
