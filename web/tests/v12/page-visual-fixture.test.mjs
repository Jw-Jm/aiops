import {test} from 'node:test';
import assert from 'node:assert/strict';
import {installPageVisualFixture,visualIdentity,visualNativeSession} from './page-visual-fixture.mjs';

test('fixture roles do not inherit operator scope and values are independent',()=>{
 const admin=visualNativeSession({roles:['platform_admin']});
 assert.deepEqual(admin.authorizedClusters,[]);assert.equal(admin.authorization.grants[0].role,'platform_admin');
 assert.equal(visualNativeSession().authorizedClusters[0].clusterUid,visualIdentity.clusterUid);
});
test('common interception serves native envelopes, supports overrides and fails closed',async()=>{
 const routes=new Map();const page={route:async(pattern,fn)=>routes.set(pattern,fn)};
 const fixture=await installPageVisualFixture(page,{handler:({path})=>path==='/api/v1/fixture-own'?{status:403,json:{error:{code:'FORBIDDEN'}}}:undefined});
 const get=async path=>{let response;await routes.get('**/api/v1/**')({request:()=>({url:()=>`http://127.0.0.1${path}`,method:()=> 'GET',postData:()=>null}),fulfill:async data=>{response=data}});return response};
 assert.equal((await get('/api/v1/auth/session')).json.data.mode,'full');
 assert.equal((await get('/api/v1/admin/clusters')).json.data[0].clusterUid,visualIdentity.clusterUid);
 assert.equal((await get('/api/v1/license/status')).json.data.active,true);
 assert.equal((await get('/api/v1/fixture-own')).status,403);
 assert.equal((await get('/api/v1/not-implemented')).status,501);
 assert.deepEqual(fixture.unhandled,[{method:'GET',path:'/api/v1/not-implemented'}]);
});
