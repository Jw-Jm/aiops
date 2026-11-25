from pathlib import Path
import subprocess,json,datetime
r=Path('artifacts/current-release');e=r/'license-acceptance/evidence';k=['kubectl','--context','orbstack'];get=lambda args:json.loads(subprocess.check_output(k+args))
pods=get(['-n','ops-system','get','pods','-o','json'])['items'];services=get(['-n','ops-system','get','svc','-o','json'])['items'];pv=get(['get','pv','-o','json'])['items'];ns=get(['get','namespace','-o','json'])['items']
expected={'ops-api','ops-web','ops-worker','ops-openbao','ops-postgresql','ops-seaweedfs','ops-victoria-logs','ops-victoria-metrics','ops-vmalert','ops-kube-state-metrics','ops-log-collector'}
# 本轮最终 ARM64 安装连续采集为正式组件：observed-profile.yaml 中 kube-state-metrics/log-collector 均为 bundled，
# 故最终构成为 12 Pod / 11 Service / 6 卷（含 log-collector 持久队列卷）；上一轮无采集阶段的 10/9/5 断言不再适用。
assert len(pods)==12 and len(services)==11 and len(pv)==6,(len(pods),len(services),len(pv))
for p in pods:
 assert p['status']['phase']=='Running' and all(c['ready']for c in p['status']['containerStatuses'])
 assert all(c['imagePullPolicy']=='Never' for c in p['spec']['containers'])
 assert any(p['metadata']['name'].startswith(n+'-')for n in expected),(p['metadata']['name'],'unexpected workload')
assert all(p['spec']['claimRef']['namespace']=='ops-system' and p['spec']['persistentVolumeReclaimPolicy']=='Delete'for p in pv)
acceptance=json.loads((e/'restart-acceptance-orbstack.json').read_text());last=acceptance['cases'][-1]
if (e/'restart-acceptance-host.json').exists():
 host=json.loads((e/'restart-acceptance-host.json').read_text())
 if host.get('hostKernelBootTimeAfter')==subprocess.check_output(['sysctl','-n','kern.boottime']).decode().strip():acceptance=host;last=host['cases'][-1]
assert last['case']in ['OrbStack stop-start 2','Actual host reboot']and last['observedStableSeconds']>=300;start=last['restartCounts'];assert {p['metadata']['uid']for p in pods}==set(start)
restarts={}
for p in pods:
 uid=p['metadata']['uid'];counts={c['name']:c['restartCount']for c in p['status']['containerStatuses']};restarts[uid]=counts
 assert counts==start[uid],(p['metadata']['name'],'restart count increased since stability start:',start[uid],'->',counts)
canaryGone=all(not p['metadata']['name'].startswith('ops-offline-install-canary')for p in pods)
report=dict(status='passed',capturedAt=datetime.datetime.now(datetime.timezone.utc).isoformat(),pods=[dict(name=p['metadata']['name'],uid=p['metadata']['uid'],ready=True,containers=[dict(name=c['name'],image=c['image'],pullPolicy=c['imagePullPolicy'])for c in p['spec']['containers']],restartCounts={c['name']:c['restartCount']for c in p['status']['containerStatuses']})for p in pods],services=[p['metadata']['name']for p in services],volumes=[dict(name=p['metadata']['name'],uid=p['metadata']['uid'],claim=p['spec']['claimRef']['name'],reclaimPolicy=p['spec']['persistentVolumeReclaimPolicy'])for p in pv],namespaces=[p['metadata']['name']for p in ns],modelState='pending',extraPlatformWorkloads=False,testCanaryRemoved=canaryGone,startupRestarts='Actual counters retained; earlier uncontrolled infrastructure restarts and expected startup retries are recorded separately in startup-restart-observations.json',stableObservationCase=last['case'],stableObservationSeconds=last['observedStableSeconds'],payloadDigest=acceptance['payloadDigest'],compositionNote='12 pods / 11 services / 6 volumes include the bundled continuous-collection components (kube-state-metrics, log-collector with persistent queue volume) that this run added relative to the 2026-11-22 base-install composition')
(e/'final-runtime.json').write_text(json.dumps(report,indent=2)+'\n');print('Twelve ready Pods, eleven Services, six new Delete-policy volumes; all workload images use Never; canary removed; restart counts unchanged since stability start.')
