import { chromium } from "@playwright/test";
import { createServer } from "node:http";
import { join, extname } from "node:path";
import { readFile } from "node:fs/promises";
import { installPageVisualFixture } from "./page-visual-fixture.mjs";
const dist = join(process.cwd(),"dist");
const refDist = "/tmp/ops-topology-reference-dist";
const mime={".html":"text/html",".js":"application/javascript",".css":"text/css",".json":"application/json",".svg":"image/svg+xml"};
function mkserver(mappings){return createServer(async(req,res)=>{try{
 const url=new URL(req.url,"http://f"); const p=decodeURIComponent(url.pathname);
 for(const [prefix,base] of mappings){ if(p.startsWith(prefix)){ let f=join(base,p.slice(prefix.length)||"index.html"); let c; try{c=await readFile(f);}catch{f=join(base,"index.html");c=await readFile(f);} res.writeHead(200,{"Content-Type":mime[extname(f)]||"application/octet-stream"}); return res.end(c);} }
 res.writeHead(404); res.end();
}catch{res.writeHead(404);res.end();}});}
const server=mkserver([["/__topology_reference/",refDist],["/",dist]]);
await new Promise(r=>server.listen(0,"127.0.0.1",r));
const origin="http://127.0.0.1:"+server.address().port;
const b=await chromium.launch({executablePath:"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",headless:true,args:["--force-color-profile=srgb","--disable-partial-raster"]});
const ctx=await b.newContext({viewport:{width:1440,height:960},deviceScaleFactor:1,locale:"zh-CN",timezoneId:"Asia/Shanghai"});
const measure = (page)=>page.evaluate(()=>{
 const p=[...document.querySelectorAll(".v12-topology-summary")][0];
 const r=document.createRange(); r.selectNodeContents(p);
 return [{cls:"codes",tag:"P",h:+r.getBoundingClientRect().width.toFixed(2),y:+r.getBoundingClientRect().x.toFixed(2),text:[...(p.textContent||"")].map(c=>c.codePointAt(0).toString(16)).join(",")}];
});
console.log("PRODUCT:", JSON.stringify(await measure(page),null,0));
const ref=await ctx.newPage();
await ref.goto(origin+"/__topology_reference/?state=SL-009");
await ref.getByRole("heading",{name:"关系拓扑"}).waitFor();
await ref.waitForTimeout(800);
console.log("REFERENCE:", JSON.stringify(await measure(ref),null,0));
await b.close(); await new Promise(r=>server.close(r));
