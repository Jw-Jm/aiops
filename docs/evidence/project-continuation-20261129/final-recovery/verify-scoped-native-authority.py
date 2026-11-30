#!/usr/bin/env python3
"""Exercise real account lifecycle, independent roles, scope and late revocation."""
import base64
import hashlib
import hmac
import http.client
import http.cookies
import importlib.util
import json
import os
from pathlib import Path
import secrets
import struct
import time
import urllib.parse
import uuid

ROOT = Path.cwd()
E = ROOT / 'docs/evidence/project-continuation-20261129/final-recovery'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
spec = importlib.util.spec_from_file_location('admin_api', E / 'api-read.py')
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
business = json.loads((module.r / 'business-values.json').read_text())
cluster, tenant = business['sp04']['clusters'][0]['ClusterUID'], business['humanAuth']['tenantId']
credentials = dict(loginName='accept-op-' + uuid.uuid4().hex[:8], initialPassword=secrets.token_urlsafe(36), password=secrets.token_urlsafe(36))
assert len(list(E.glob('registry-*-activation.json'))) >= 10, 'finish recipe publication before sharing the administrator TOTP counter'
os.umask(0o077)
private = P / 'scoped-operator-credentials.json'
private.write_text(json.dumps(credentials))


class Operator:
    cookie = ''
    csrf = ''

    def call(self, method, path, body=None, expected=(200,), tenant_id=None):
        headers = {'Origin': business['humanAuth']['publicOrigin'], 'Sec-Fetch-Site': 'same-origin', 'X-Tenant-ID': tenant_id or tenant}
        if self.cookie:
            headers['Cookie'] = '__Host-ops-session=' + self.cookie
        if method != 'GET':
            headers.update({'Content-Type': 'application/json', 'X-CSRF-Token': self.csrf, 'Idempotency-Key': str(uuid.uuid4())})
        connection = http.client.HTTPConnection('127.0.0.1', 28082, timeout=30)
        connection.request(method, path, body=json.dumps(body, ensure_ascii=False, separators=(',', ':')).encode() if body is not None else None, headers=headers)
        response = connection.getresponse()
        status, data = response.status, json.loads(response.read())
        if value := response.getheader('Set-Cookie'):
            cookie = http.cookies.SimpleCookie()
            cookie.load(value)
            if '__Host-ops-session' in cookie:
                self.cookie = cookie['__Host-ops-session'].value
                (P / 'scoped-operator-session').write_text(self.cookie)
        connection.close()
        if isinstance(data.get('data'), dict) and 'csrf' in data['data']:
            self.csrf = data['data']['csrf']['token']
        assert status in expected, f'{method} {path}: {status} {data.get("code", "unexpected response")}'
        return status, data

    def session(self):
        return self.call('GET', '/api/v1/auth/session')[1]['data']

    def totp(self):
        key = credentials['secret']
        key = base64.b32decode(key + '=' * ((8 - len(key) % 8) % 8))
        digest = hmac.digest(key, struct.pack('>Q', int(time.time() // 30)), 'sha1')
        offset = digest[-1] & 15
        return str((int.from_bytes(digest[offset:offset + 4], 'big') & 0x7fffffff) % 1000000).zfill(6)


observations = []
user_id = None
binding = None
revoked = False
with module.API() as admin:
    admin.login((P / 'administrator-password').read_text())
    admin.session()

    def current():
        users = admin.call('GET', '/api/v1/admin/users')['data']
        return next(user for user in users if user['userId'] == user_id)

    try:
        created = admin.write('scoped-user-created.json', 'user_administration', 'POST', '/api/v1/admin/users',
                              dict(loginName=credentials['loginName'], displayName='权限验收临时运维员', initialPassword=credentials['initialPassword']))
        user_id = created['userId']
        operator = Operator()
        login = operator.call('POST', '/api/v1/auth/login', dict(loginName=credentials['loginName'], password=credentials['initialPassword'], deviceLabel='owned scoped authority acceptance'), (201,))[1]['data']
        operator.call('POST', '/api/v1/auth/password:change', dict(currentPassword=credentials['initialPassword'], newPassword=credentials['password'], expectedCredentialVersion=login['revocation']['credentialVersion']), (201,))
        session = operator.session()
        enrollment = operator.call('POST', '/api/v1/auth/mfa/enrollments', dict(method='totp', expectedCredentialVersion=session['revocation']['credentialVersion']), (201,))[1]['data']
        credentials['secret'] = urllib.parse.parse_qs(urllib.parse.urlparse(enrollment['otpauthUri']).query)['secret'][0]
        private.write_text(json.dumps(credentials))
        challenge = operator.call('POST', '/api/v1/auth/step-up-challenges', dict(operation='mfa_enrollment', target=dict(kind='mfa_enrollment', enrollmentId=enrollment['enrollmentId'], revision=1), expectedSessionVersion=session['revocation']['sessionVersion']), (201,))[1]['data']
        revision = challenge['revision']
        for kind, value in [('password', credentials['password']), ('totp', operator.totp())]:
            verified = operator.call('POST', '/api/v1/auth/step-up-challenges/' + challenge['challengeId'] + ':verify', dict(method=kind, credential=value, expectedChallengeRevision=revision))[1]['data']
            revision = verified['revision']
        assert verified['verified']
        time.sleep(30 - time.time() % 30 + 0.2)
        operator.call('POST', '/api/v1/auth/mfa/enrollments/' + enrollment['enrollmentId'] + ':verify', dict(totpCode=operator.totp(), expectedEnrollmentRevision=1, stepUp=dict(challengeId=challenge['challengeId'], sessionRef=session['sessionRef'])))
        operator.session()
        status, _ = operator.call('GET', '/api/v1/resources?clusterUid=' + cluster, expected=(401, 403))
        observations.append(dict(case='active MFA account without operational grant', status=status, denied=True))
        user = current()
        binding = admin.write('scoped-user-granted.json', 'user_administration', 'POST', '/api/v1/admin/role-bindings',
                              dict(userId=user_id, role='operator', scope=dict(clusterUids=[cluster], namespaces=['ops-system']), expectedAuthorizationVersion=user['revocation']['authorizationVersion'], reason='限定验收运维角色与单命名空间'))
        operator.call('POST', '/api/v1/auth/login', dict(loginName=credentials['loginName'], password=credentials['password'], deviceLabel='fresh scoped authority'), (201,))
        operator.session()
        _, result = operator.call('GET', '/api/v1/resources?clusterUid=' + cluster)
        rows = result['data']
        assert rows and all(row.get('namespace') == 'ops-system' for row in rows)
        observations.append(dict(case='operator resource scope', status=200, rows=len(rows), allNamespaces='ops-system'))
        history = json.loads((E / 'history-read-fixture.json').read_text())
        fact = history['historicalFact']
        _, archived = operator.call('GET', '/api/v1/evidence/' + fact['id'])
        assert archived['data']['resourceCanonicalId'] == fact['canonical_id'] and archived['data']['contentDigest'] == fact['content_digest']
        assert archived['data']['replayState'] == 'archived_verified' and archived['data']['factSlice']
        observations.append(dict(case='authorized retained evidence for an actually deleted Pod UID', status=200,
                                 evidenceId=fact['id'], deletedPodUID=history['deletedPodUID'], currentPodAbsent=True))
        outside = history['outsideNamespaceFact']
        status, _ = operator.call('GET', '/api/v1/evidence/' + outside['id'], expected=(403,))
        observations.append(dict(case='retained evidence outside namespace grant', status=status, denied=True))
        for path in ['/api/v1/admin/users', '/api/v1/admin/model-connections']:
            status, _ = operator.call('GET', path, expected=(403,))
            observations.append(dict(case='operator does not gain platform_admin', path=path, status=status, denied=True))
        status, result = operator.call('GET', '/api/v1/resources?clusterUid=' + cluster, tenant_id=str(uuid.uuid4()))
        assert result['data'] and all(row['tenantId'] == tenant and row.get('namespace') == 'ops-system' for row in result['data'])
        observations.append(dict(case='spoofed tenant header cannot switch server-bound native tenant', status=status, authenticatedTenantUnchanged=True))
        status, _ = operator.call('GET', '/api/v1/resources?clusterUid=' + str(uuid.uuid4()), expected=(403, 404))
        observations.append(dict(case='ungranted cluster scope', status=status, denied=True))
        user = current()
        admin.write('scoped-user-revoked.json', 'user_administration', 'PATCH', '/api/v1/admin/role-bindings/' + binding['bindingId'] + '/status',
                    dict(userId=user_id, expectedRevision=user['revocation']['authorizationVersion'], status='disabled', reason='验收撤销后旧会话必须立即拒绝'), expected=200)
        revoked = True
        status, _ = operator.call('GET', '/api/v1/resources?clusterUid=' + cluster, expected=(401, 403))
        observations.append(dict(case='old cookie after grant withdrawal', status=status, denied=True, reauthenticated=False))
        status, _ = operator.call('GET', '/api/v1/evidence/' + fact['id'], expected=(401, 403))
        observations.append(dict(case='old cookie archived evidence after withdrawal', status=status, denied=True, reauthenticated=False))
        (E / 'scoped-native-authority.json').write_text(json.dumps(dict(status='passed', clusterUID=cluster, tenantId=tenant, userId=user_id,
            mfaEnrolled=True, passwordRotated=True, observations=observations, scope='real HTTP/account/role, current scope and a retained deleted-Pod UID; not all historical identities, concurrent races or SSE'), indent=2) + '\n')
    finally:
        if user_id:
            if binding and not revoked:
                user = current()
                admin.write('scoped-user-emergency-revoked.json', 'user_administration', 'PATCH', '/api/v1/admin/role-bindings/' + binding['bindingId'] + '/status',
                            dict(userId=user_id, expectedRevision=user['revocation']['authorizationVersion'], status='disabled', reason='验收中断后收回临时运维授权'), expected=200)
            user = current()
            admin.write('scoped-user-disabled.json', 'user_administration', 'PATCH', '/api/v1/admin/users/' + user_id,
                        dict(status='disabled', expectedRevision=user['revision']), expected=200)
print('Scoped native account/roles/revocation verified; fixture account disabled and audit identity retained')
