// Explicit visual protocol fixture for the production router/AppShell. This is
// neither a verified login nor a real source/API acceptance environment.
export const visualIdentity = Object.freeze({
  tenantId: '11111111-1111-4111-8111-111111111111',
  userId: '22222222-2222-4222-8222-222222222222',
  clusterId: '33333333-3333-4333-8333-333333333333',
  clusterUid: 'visual-east',
  clusterName: '视觉验收集群',
  observedAt: '2026-12-02T01:40:00Z',
});
const envelope = data => ({ data, requestId: 'visual-protocol-fixture' });
export function visualNativeSession({roles=['operator','platform_admin'], displayName='Visual Fixture', clusters, ...overrides}={}) {
  const clusterRows=clusters??[{clusterId:visualIdentity.clusterId,clusterUid:visualIdentity.clusterUid,displayName:visualIdentity.clusterName}];
  return {
    sessionRef:'session:visual-protocol-fixture',accountRevision:1,
    subject:'native:'+visualIdentity.userId,loginName:'visual-fixture',displayName,
    tenantId:visualIdentity.tenantId,mode:'full',authMethods:['password','totp'],
    acr:'urn:ops:loa:2',issuedAt:'2026-12-02T00:00:00Z',
    absoluteExpiresAt:'2099-01-01T00:00:00Z',idleExpiresAt:'2099-01-01T00:00:00Z',
    mustChangePassword:false,mustReenrollMfa:false,
    revocation:{credentialVersion:1,sessionVersion:1,authorizationVersion:1},
    csrf:{headerName:'X-CSRF-Token',token:'visual-fixture-csrf-token-not-real',cookieName:'__Host-ops-session',sameSite:'Strict'},
    authorization:{grants:roles.map((role,i)=>({bindingId:`44444444-4444-4444-8444-${String(i+1).padStart(12,'0')}`,userId:visualIdentity.userId,tenantId:visualIdentity.tenantId,role,scope:{clusterUids:clusterRows.map(c=>c.clusterUid),namespaces:[]},authorizationVersion:1,grantedAt:'2026-12-02T00:00:00Z',revokedAt:null}))},
    authorizedClusters:roles.includes('operator')?clusterRows:[],
    administratorState:{activeAdministrators:1,isAdministrator:roles.includes('platform_admin'),isLastActiveAdministrator:roles.includes('platform_admin')},
    ...overrides,
  };
}

// handler({method,path,url,body,request,fixture}) returns a Playwright fulfil
// object (e.g. {json:{data:...}}), or undefined for the common defaults below.
// Unhandled APIs fail closed with 501, never falling through to a live backend.
export async function installPageVisualFixture(page, {session,roles,displayName,clusters,license,handler}={}) {
  const fixture={identity:visualIdentity,session:session??visualNativeSession({roles,displayName,clusters}),clusters:clusters??[{clusterId:visualIdentity.clusterId,clusterUid:visualIdentity.clusterUid,displayName:visualIdentity.clusterName,status:'active',revision:1,distribution:'kubernetes',actualVersions:{kubernetes:'v1.35.6'},capabilities:{kubernetes:true,kubevirt:false,cdi:false}}]};
  const requests=[],unhandled=[];
  await page.route('**/runtime-config.json',route=>route.fulfill({json:{auth:{mode:'native'}}}));
  await page.route('**/api/v1/**',async route=>{
    const request=route.request(), url=new URL(request.url()),method=request.method(),path=url.pathname;
    let body;
    if(request.postData()) {try{body=request.postDataJSON();}catch{body=request.postData();}}
    const info={method,path,url,body,request,fixture};
    requests.push({method,path,query:url.search});
    const response=handler?await handler(info):undefined;
    if(response!==undefined) {await route.fulfill(response);return;}
    if(method==='GET'&&path==='/api/v1/auth/session') {await route.fulfill({json:envelope(fixture.session)});return;}
    if(method==='GET'&&path==='/api/v1/admin/clusters') {await route.fulfill({json:{...envelope(fixture.clusters),meta:{nextCursor:null}}});return;}
    if(method==='GET'&&path==='/api/v1/license/status') {await route.fulfill({json:envelope(license??{schemaVersion:'cluster-license-status/v1',status:'ACTIVE',active:true})});return;}
    unhandled.push({method,path});
    await route.fulfill({status:501,json:{error:{code:'VISUAL_FIXTURE_UNHANDLED',message:'No visual protocol response was defined for this request',retryable:false},requestId:'visual-protocol-fixture'}});
  });
  return {fixture,requests,unhandled};
}

export async function settlePageVisual(page) {
  await page.evaluate(()=>document.fonts.ready);
  await page.mouse.move(0,0);
  await page.waitForTimeout(250);
}
