from pathlib import Path
import json,datetime,importlib.util
r=Path.cwd()/'artifacts/current-release';e=r/'license-acceptance/evidence';spec=importlib.util.spec_from_file_location('direct',e/'native-api-direct.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);cluster=json.loads((r/'license-acceptance/business-values.json').read_text())['sp04']['clusters'][0]['ClusterUID'];results=[]
with m.API()as api:
 api.cookie='';api.login((m.p/'administrator-password').read_text());api.session()
 for fact in json.loads((e/'fault-archive-read.json').read_text())['facts']:
  item=api.call('GET','/api/v1/evidence/'+fact['evidenceId']+'?clusterUid='+cluster)['data'];assert item['archiveRef']==fact['archiveRef']and item['contentDigest']==fact['contentDigest']and item['replayState']=='archived_verified';results.append({'evidenceId':fact['evidenceId'],'originalObjectVersionId':fact['archiveRef']['object']['versionId'],'ciphertextDigest':fact['archiveRef']['ciphertextDigest'],'contentDigestUnchanged':True,'sameTransitKeyVersion':True,'nativeAuthenticatedArchiveRead':True})
(e/'post-restart-protected-read.json').write_text(json.dumps({'status':'passed','capturedAt':datetime.datetime.now(datetime.timezone.utc).isoformat(),'payloadDigest':json.loads((r/'arm64/bundle.lock.json').read_text())['payload']['digest'],'directHTTPS':True,'facts':results},indent=2)+'\n');print('Same pre-restart encrypted evidence read through direct authenticated HTTPS with unchanged version and key identity.')
