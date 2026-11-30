#!/usr/bin/env python3
"""Prepare independent private installation inputs for the owned test cluster."""
import base64
import datetime
import json
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import sys
import uuid

import yaml
from cryptography import x509
from cryptography.hazmat.primitives.serialization import Encoding

os.umask(0o077)
ROOT = Path.cwd()
BASE = ROOT / 'artifacts/current-release/project-advance-20261129'
E = ROOT / 'docs/evidence/project-continuation-20261129/final-recovery'
P = Path.home() / '.local/share/ops-platform/acceptance-20261130-5h'
owner = json.loads((P / 'owner.json').read_text())
CTX = 'kind-' + owner['name']
ENV = {**os.environ, 'KUBECONFIG': str(P / 'kubeconfig')}
TOOL = str(BASE / 'opsctl-host')
assert owner['status'] == 'ready' and owner['mainContextUnchanged']


def run(args, **kwargs):
    return subprocess.check_output(args, env=ENV, stderr=subprocess.PIPE, **kwargs)


def save(name, value):
    path = P / name
    with path.open('x') as stream:
        stream.write(json.dumps(value, indent=2) + '\n')
    return path


def cert(name, service):
    ca, key, leaf, private, csr, ext = [P / (name + suffix) for suffix in ('-ca.pem', '-ca.key', '.crt', '.key', '.csr', '.ext')]
    run(['openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-keyout', str(key), '-out', str(ca), '-days', '365',
         '-subj', '/CN=ops-owned-acceptance-' + name, '-addext', 'basicConstraints=critical,CA:TRUE', '-addext', 'keyUsage=critical,keyCertSign,cRLSign'])
    dns = [service, service + '.ops-system.svc', service + '.ops-system.svc.cluster.local']
    san = ','.join('DNS:' + x for x in dns)
    if name == 'web':
        san += ',DNS:localhost,IP:127.0.0.1'
    ext.write_text('basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=' + san + '\n')
    run(['openssl', 'req', '-new', '-newkey', 'rsa:2048', '-nodes', '-keyout', str(private), '-out', str(csr), '-subj', '/CN=' + dns[-1]])
    run(['openssl', 'x509', '-req', '-in', str(csr), '-CA', str(ca), '-CAkey', str(key), '-CAcreateserial', '-out', str(leaf), '-days', '90', '-extfile', str(ext)])
    return dict(ca=ca.read_text(), certificate=leaf.read_text(), privateKey=private.read_text())


tenant = str(uuid.uuid4())
issuer = P / 'isolated-test-issuer'
issuer.mkdir(mode=0o700, exist_ok=True)
key = issuer / 'license-signing-key.pem'
shutil.copyfile(Path.home() / '.local/share/ops-platform/issuer/license-signing-key.pem', key)
key.chmod(0o600)
request = P / 'cluster-request.json'
if not request.exists():
    run([TOOL, 'license', 'request', '--context', CTX, '--output', str(request)])
assert json.loads(request.read_text())['clusterUID'] == owner['clusterUID']
issued = json.loads(run([TOOL, 'license', 'issue', '--request', str(request), '--signing-key', str(key), '--output', str(P / 'cluster.lic')]))
(E / 'isolated-license-issued.json').write_text(json.dumps(dict(**issued, scope='owned temporary acceptance cluster; separate test register, not production issuer register', signingKeyNeverMountedInCustomerCluster=True), indent=2) + '\n')
# The test register and license remain available for same-cluster reinstall;
# the issuer private key is no longer needed on this acceptance workstation path.
key.unlink()

bao, archive, web = cert('openbao', 'ops-openbao'), cert('archive', 'ops-seaweedfs-s3'), cert('web', 'ops-web')
reg = P / 'registry-signing-key.pem'
run(['openssl', 'genpkey', '-algorithm', 'ED25519', '-out', str(reg)])
public = run(['openssl', 'pkey', '-in', str(reg), '-pubout', '-outform', 'DER'])[-32:]
credential = lambda: dict(accessKey=secrets.token_hex(16), secretKey=secrets.token_hex(32))
admin = credential()
creds = dict(schemaVersion='ops-archive-credentials/v2', tenants=[dict(tenantId=tenant, roles={k: credential() for k in ['write', 'read', 'protect', 'cleanup']})])
save('archive-iam-input.json', dict(schemaVersion=1, bucket='ops-owned-acceptance', bootstrapAdmin=admin, credentials=creds))
run([TOOL, 'bootstrap', 'archive-iam', '--secrets-file', str(P / 'archive-iam-input.json'), '--output', str(P / 'archive-iam.json')])
environment = dict(schemaVersion=1, context=CTX, namespace='ops-system', humanAuthMode='native', publicTrust={
    'openbao-ca.pem': bao['ca'], 'archive-ca.pem': archive['ca'], 'archive-bucket': 'ops-owned-acceptance',
    'registry-trust.json': json.dumps({'owned-acceptance': base64.b64encode(public).decode()})})
dependencies = [dict(name='ops-postgresql-auth', data=dict(username='ops_bootstrap', password=secrets.token_hex(32))),
                dict(name='ops-seaweedfs-auth', data=admin),
                dict(name='ops-openbao-bootstrap-tls', data={'tls.crt': bao['certificate'], 'tls.key': bao['privateKey']}),
                dict(name='ops-seaweedfs-tls', data={'tls.crt': archive['certificate'], 'tls.key': archive['privateKey']}),
                dict(name='ops-seaweedfs-iam', data={'s3.json': (P / 'archive-iam.json').read_text()})]
save('environment.json', environment)
save('dependency-secrets.json', dependencies)
save('archive-credentials.json', creds)
save('archive-bootstrap-private.json', admin)
save('database-logins.json', dict(schemaVersion=1, **{k: dict(name='ops_owned_' + k, password=secrets.token_hex(32)) for k in ['migration', 'api', 'worker']}))
save('web-tls.json', {'web.crt': web['certificate'], 'web.key': web['privateKey']})
save('victoria-private.json', dict(schemaVersion=1, sources=[dict(name=name, **cert(name, service), username='ops_owned_' + name, password=secrets.token_hex(32))
     for name, service in [('victoriametrics', 'ops-victoria-metrics'), ('victorialogs', 'ops-victoria-logs')]]))

profile = yaml.safe_load((ROOT / 'deploy/profiles/kubernetes-containerd.yaml').read_text())
profile['profileId'] = 'owned-arm64-acceptance-20261129'
profile['components']['keycloak'].update(mode='disabled', disabledReason='native human identity selected')
for name in ['victoriaMetrics', 'victoriaLogs']:
    profile['components'][name]['endpoint'] = profile['components'][name]['endpoint'].replace('http:', 'https:')
previous = yaml.safe_load((ROOT / 'artifacts/current-release/license-acceptance/install-profile-input.yaml').read_text())
for name in ['vlagent', 'kube-state-metrics']:
    profile['components'][name] = previous['components'][name]
    profile['profiles']['core'].append(name)
for component in profile['components'].values():
    if component.get('mode') != 'disabled':
        component['namespace'] = 'ops-system'
profile['kubernetes']['storageClass'] = 'standard'
(BASE / 'profile-template.yaml').write_text(yaml.safe_dump(profile, sort_keys=False))
defer_profile = '--defer-profile-detection' in sys.argv[1:]
if not defer_profile:
    run([TOOL, 'profile', 'detect', '--context', CTX, '--catalog', str(BASE / 'build-source-final/bundle/component-catalog.yaml'), '-f', str(BASE / 'profile-template.yaml'), '-o', str(BASE / 'profile-detected.yaml')])
    run([TOOL, 'profile', 'resolve', '--catalog', str(BASE / 'build-source-final/bundle/component-catalog.yaml'), '-f', str(BASE / 'profile-detected.yaml'), '-o', str(BASE / 'profile-resolved.yaml')])
    resolved = yaml.safe_load((BASE / 'profile-resolved.yaml').read_text())
    assert resolved['runtime']['imageImporter'] == 'containerd_ctr' and resolved['installable']
node = json.loads(run(['kubectl', '--context', CTX, 'get', 'nodes', '-o', 'json']))['items'][0]
pod = json.loads(run(['kubectl', '--context', CTX, '-n', 'kube-system', 'get', 'pods', '-l', 'k8s-app=kube-dns', '-o', 'json']))['items'][0]
endpoint = json.loads(run(['kubectl', '--context', CTX, '-n', 'default', 'get', 'endpointslices', '-l', 'kubernetes.io/service-name=kubernetes', '-o', 'json']))['items'][0]
ip, port = endpoint['endpoints'][0]['addresses'][0], endpoint['ports'][0]['port']
b = json.loads((ROOT / 'artifacts/current-release/license-acceptance/business-values.json').read_text())
oldtenant, oldcluster = b['sp06']['tenants'][0], b['sp04']['clusters'][0]['ClusterUID']
b = json.loads(json.dumps(b).replace(oldtenant, tenant).replace(oldcluster, owner['clusterUID']))
b['sp04']['allowedWorkerCIDRs'] = [node['spec']['podCIDR']]
b['sp04']['kubernetesAPI'].update(cidrs=[ip + '/32'], port=port)
for cluster in b['sp04']['clusters']:
    cluster.update(SourceID=str(uuid.uuid4()), Endpoint='https://' + ip + ':' + str(port))
for source in b['sp04']['sources']:
    source['Binding']['SourceID'] = str(uuid.uuid4())
    source.pop('AnalysisQualifications', None)
    source['ScopeProbe'].update(resourceCanonicalId=f"k8s+v1://{tenant}/{owner['clusterUID']}/core/Pod/{pod['metadata']['uid']}", namespace='kube-system',
                                **{'from': pod['metadata']['creationTimestamp'], 'to': datetime.datetime.now(datetime.timezone.utc).isoformat()})
origin = 'https://localhost:31443'
b['humanAuth'].update(tenantId=tenant, publicOrigin=origin)
b['sp08'].update(publicOrigin=origin, ingressCIDRs=['127.0.0.1/32', ip + '/32'])
chain = run(['docker', 'exec', owner['nodeContainerID'], 'cat', '/var/lib/kubelet/pki/kubelet.crt'])
authorities = [c for c in x509.load_pem_x509_certificates(chain) if c.extensions.get_extension_for_class(x509.BasicConstraints).value.ca]
assert len(authorities) == 1, 'owned test node requires one explicit kubelet serving CA'
b['collection'].update(nodeName=node['metadata']['name'], nodeAddress=ip,
                       kubeletCA=authorities[0].public_bytes(Encoding.PEM).decode())
(BASE / 'business-values.json').write_text(json.dumps(b, indent=2) + '\n')
save('installation-identities.json', dict(tenantId=tenant, clusterUID=owner['clusterUID'], nodeUID=node['metadata']['uid'], context=CTX))
(E / 'isolated-install-inputs.json').write_text(json.dumps(dict(tenantId=tenant, clusterUID=owner['clusterUID'], modelState='pending', humanAuth='native',
    context=CTX, profileInstallable=None if defer_profile else True, profileDetectionDeferred=defer_profile,
    sourceAnalysisQualifications=[], publicOrigin=origin, privateInputsOutsideRepository=True, productionIssuerRegisterModified=False), indent=2) + '\n')
print('Independent inputs prepared; no platform namespace created')
