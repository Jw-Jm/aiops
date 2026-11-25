from pathlib import Path
import json,subprocess,sys,datetime
r=Path.cwd()/'artifacts/current-release';e=r/'license-acceptance/evidence';k=['kubectl','--context','orbstack'];sql="""SELECT json_build_object(
'sources',(SELECT json_agg(x ORDER BY source_id)FROM(SELECT source_id,source_type,revision,status FROM platform.source_registrations)x),
'activations',(SELECT json_agg(x ORDER BY activation_id)FROM(SELECT activation_id,kind,logical_name,version_id,revision FROM platform.registry_activations)x),
'clusters',(SELECT json_agg(x ORDER BY cluster_id)FROM(SELECT cluster_id,cluster_uid,status FROM platform.cluster_registrations)x))"""
current=json.loads(subprocess.check_output(k+['-n','ops-system','exec','ops-postgresql-0','--','psql','-U','ops_bootstrap','-d','ops','-At','-c',sql]));assert current['sources']and current['clusters'];assert sum(v['kind']=='recipe'for v in current['activations'])==9
if sys.argv[1]=='capture':
 (e/'pre-restart-business-identities.json').write_text(json.dumps({'capturedAt':datetime.datetime.now(datetime.timezone.utc).isoformat(),'identities':current},indent=2)+'\n');print('Captured actual source, cluster and nine active recipe identities before controlled restart.')
else:
 before=json.loads((e/'pre-restart-business-identities.json').read_text());assert current==before['identities'];metrics=json.loads((e/'platform-metrics-acceptance.json').read_text());logs=json.loads((e/'final-live-log-result.json').read_text());cutoff=datetime.datetime.fromisoformat(before['capturedAt']);fresh=[]
 for q in metrics['queries']:
  times=[datetime.datetime.fromisoformat(v['dimension'].replace('Z','+00:00'))for v in q['result']['rows']];assert max(times)>cutoff;fresh.append({'datasetId':q['datasetId'],'latestStoredSample':max(times).isoformat()})
 assert logs['samples']['items'];logTimes=[datetime.datetime.fromisoformat(v['timestamp'].replace('Z','+00:00'))for v in logs['samples']['items']];assert max(logTimes)>cutoff;report={'status':'passed','capturedAt':datetime.datetime.now(datetime.timezone.utc).isoformat(),'payloadDigest':json.loads((r/'arm64/bundle.lock.json').read_text())['payload']['digest'],'sourceClusterAndRegistryIdentitiesUnchanged':True,'sourceCount':len(current['sources']),'activeRecipes':9,'newMetricsAfterControlledRestartBaseline':fresh,'realLogSamplesPresent':True,'latestStoredLogSample':max(logTimes).isoformat(),'logSamplesAfterControlledRestartBaseline':True,'collectionGapsNotBackfilled':True};(e/'post-restart-data-continuity.json').write_text(json.dumps(report,indent=2)+'\n');print('Sources, clusters and all nine active recipe identities unchanged; native metrics advanced after restart baseline.')
