"""Native, network-isolated migration proof; never connects to the installed platform."""
from pathlib import Path
import datetime
import hashlib
import json
import os
import secrets
import shutil
import subprocess
import tempfile
import time
import urllib.parse

root = Path.cwd()
out = Path(__file__).resolve().parent
assert root.name == "platform"
assert not (out / "forward-migration-arm64.json").exists()
private = Path(tempfile.mkdtemp(prefix="ops-forward88-"))
private.chmod(0o700)
name = "ops-forward88-" + secrets.token_hex(5)
image = "sha256:75731e2765e7d0c8bb7dea960ef3bdcde68d16314991ab2057a2a74ea0fff257"
binary = root / "artifacts/current-release/migration-rebuild-arm64/db-migrate"
opsctl = root / "artifacts/current-release/runtime-arm64-license-final/opsctl"
migrations = root / "migrations"
password, loginpassword = secrets.token_hex(32), secrets.token_hex(32)
sha = lambda p: "sha256:" + hashlib.sha256(p.read_bytes()).hexdigest()
admission = json.loads((root / "third_party/admission/migration-tool-source.json").read_text())
assert sha(binary) == admission["binarySHA256"]
report = {"status": "failed", "startedAt": datetime.datetime.now(datetime.timezone.utc).isoformat(),
          "architecture": "linux/arm64", "binarySHA256": sha(binary), "bootstrapCLI": sha(opsctl),
          "postgresImage": image, "scope": "owned isolated databases, no installed platform access",
          "migrationFiles": {p.name: sha(p) for p in sorted(migrations.glob("*.sql"))}, "cases": []}
created = False


def call(args, data=None, check=True):
    result = subprocess.run(args, input=data, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=120)
    if check and result.returncode:
        raise RuntimeError(result.stdout.decode().replace(password, "[REDACTED]").replace(loginpassword, "[REDACTED]"))
    return result


def sql(db, text, check=True):
    return call(["docker", "exec", "-i", name, "psql", "-U", "postgres", "-d", db,
                 "-XAt", "-v", "ON_ERROR_STOP=1"], text.encode(), check)


def scalar(db, text):
    return sql(db, text).stdout.decode().strip()


def run(db, target, restricted=True):
    user, pwd = (db + "_migrator", loginpassword) if restricted else ("postgres", password)
    query = {"sslmode": "disable"}
    if restricted:
        query["options"] = "-c role=migration_role"
    dsn = "postgresql://" + user + ":" + pwd + "@127.0.0.1:5432/" + db + "?" + urllib.parse.urlencode(query, quote_via=urllib.parse.quote)
    env = private / "migration.env"
    env.write_text("SP03_MIGRATION_DATABASE_URL=" + dsn + "\n")
    env.chmod(0o600)
    result = call(["docker", "run", "--rm", "--pull=never", "--read-only", "--network=container:" + name,
                   "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--env-file", str(env),
                   "--mount", f"type=bind,source={binary},target=/db-migrate,readonly",
                   "--mount", f"type=bind,source={migrations},target=/migrations,readonly",
                   "--entrypoint", "/db-migrate", image, "-dir", "/migrations", "-to", str(target)], check=False)
    raw = result.stdout.decode()
    assert password not in raw and loginpassword not in raw
    (out / f"{db}-{target}-{len(report['cases'])}.log").write_text(raw)
    return result.returncode


def bootstrap(db):
    config = {"schemaVersion": 1, "migration": {"name": db + "_migrator", "password": loginpassword},
              "api": {"name": db + "_api", "password": secrets.token_hex(32)},
              "worker": {"name": db + "_worker", "password": secrets.token_hex(32)}}
    configfile, env = private / "logins.json", private / "bootstrap.env"
    configfile.write_text(json.dumps(config)); configfile.chmod(0o600)
    env.write_text("OPS_BOOTSTRAP_DATABASE_URL=postgresql://postgres:" + password + "@127.0.0.1:5432/" + db + "?sslmode=disable\n")
    env.chmod(0o600)
    call(["docker", "run", "--rm", "--pull=never", "--read-only", "--network=container:" + name,
          "--env-file", str(env), "--mount", f"type=bind,source={opsctl},target=/opsctl,readonly",
          "--mount", f"type=bind,source={private},target=/private,readonly", "--entrypoint", "/opsctl", image,
          "bootstrap", "database-logins", "--secrets-file", "/private/logins.json"])
    assert scalar(db, "SELECT rolsuper OR rolbypassrls OR rolcreatedb OR rolcreaterole FROM pg_roles WHERE rolname='" + db + "_migrator'") == "f"


def version(db):
    return int(scalar(db, "SELECT max(version_id) FROM public.goose_db_version WHERE is_applied"))


try:
    platform = json.loads(call(["docker", "image", "inspect", image]).stdout)[0]
    assert platform["Architecture"] == "arm64" and platform["Os"] == "linux"
    env = private / "postgres.env"
    env.write_text("POSTGRES_PASSWORD=" + password + "\nPOSTGRES_DB=forward88_fresh\n"); env.chmod(0o600)
    call(["docker", "run", "-d", "--pull=never", "--name", name, "--network", "none",
          "--label", "ops.platform.owner=project-closeout-20261204", "--memory", "512m", "--cpus", "1",
          "--env-file", str(env), "--tmpfs", "/var/lib/postgresql/data:rw,nosuid,nodev,size=512m", image])
    created = True
    for _ in range(60):
        if call(["docker", "exec", name, "pg_isready", "-U", "postgres"], check=False).returncode == 0:
            break
        time.sleep(0.5)
    assert run("forward88_fresh", 1, False) == 0
    bootstrap("forward88_fresh")
    assert run("forward88_fresh", 0) == 0 and version("forward88_fresh") == 88
    assert scalar("forward88_fresh", "SELECT count(*) FROM platform.tenants") == "0"
    for target in (0, 79):
        assert run("forward88_fresh", target) == 0 and version("forward88_fresh") == 88
    assert run("forward88_fresh", -1) != 0 and version("forward88_fresh") == 88
    report["cases"].append({"case": "fresh_1_to88_restricted_empty_business_retry_lower_negative", "passed": True})

    scalar("forward88_fresh", "CREATE DATABASE forward88_upgrade")
    assert run("forward88_upgrade", 1, False) == 0
    bootstrap("forward88_upgrade")
    assert run("forward88_upgrade", 79) == 0
    tenant, source = "11111111-1111-4111-8111-111111111180", "22222222-2222-4222-8222-222222222280"
    scalar("forward88_upgrade", f"INSERT INTO platform.tenants(tenant_id,slug,display_name) VALUES('{tenant}','forward80-fixture','migration fixture'); INSERT INTO platform.source_registrations(tenant_id,source_id,source_type,instance_key,auth_ref) VALUES('{tenant}','{source}','kubernetes','forward80-fixture','openbao://fixture/source'); INSERT INTO platform.resource_observation_coverage(tenant_id,source_id,source_revision,gvr,watch_connected,watch_continuous,has_error) VALUES('{tenant}','{source}',1,'/v1/pods',true,true,false)")
    before = scalar("forward88_upgrade", "SELECT md5(to_jsonb(c)::text) FROM platform.resource_observation_coverage c")
    assert run("forward88_upgrade", 80) == 0 and version("forward88_upgrade") == 80
    after = scalar("forward88_upgrade", "SELECT md5((to_jsonb(c)-'collector_id'-'source_scope_digest'-'last_probe_at'-'checkpoint_kind')::text) FROM platform.resource_observation_coverage c")
    assert before == after
    assert scalar("forward88_upgrade", "SELECT checkpoint_kind='legacy' AND collector_id IS NULL AND source_scope_digest IS NULL AND last_probe_at IS NULL FROM platform.resource_observation_coverage") == "t"
    assert scalar("forward88_upgrade", "SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='platform.history_recording_origins'::regclass") == "t"
    assert scalar("forward88_upgrade", "SELECT has_column_privilege('worker_runtime_role','platform.history_recording_origins','tenant_id','INSERT') AND NOT has_column_privilege('worker_runtime_role','platform.history_recording_origins','recording_started_at','INSERT') AND NOT has_table_privilege('worker_runtime_role','platform.history_recording_origins','UPDATE') AND NOT has_column_privilege('api_runtime_role','platform.history_recording_origins','tenant_id','INSERT')") == "t"
    scalar("forward88_upgrade", f"BEGIN; SET ROLE worker_runtime_role; SELECT set_config('app.tenant_id','{tenant}',true); INSERT INTO platform.history_recording_origins(tenant_id) VALUES('{tenant}'); COMMIT")
    refused = sql("forward88_upgrade", f"BEGIN; SET ROLE worker_runtime_role; SELECT set_config('app.tenant_id','{tenant}',true); INSERT INTO platform.history_recording_origins(tenant_id,recording_started_at) VALUES('{tenant}',clock_timestamp()-interval '1 year')", check=False)
    assert refused.returncode != 0
    refused = sql("forward88_upgrade", f"INSERT INTO platform.resource_observation_coverage(tenant_id,source_id,source_revision,gvr,watch_connected,watch_continuous,has_error,checkpoint_kind) VALUES('{tenant}','{source}',1,'/v1/pods',true,true,false,'heartbeat')", check=False)
    assert refused.returncode != 0 and b"resource_coverage_proof_identity" in refused.stdout
    assert run("forward88_upgrade", 80) == 0 and version("forward88_upgrade") == 80
    report["cases"].append({"case": "upgrade79_to80_legacy_unchanged_RLS_roles_no_backdating_identity_guard_retry", "passed": True})
    assert run("forward88_upgrade", 0) == 0 and version("forward88_upgrade") == 88
    assert scalar("forward88_upgrade", "SELECT md5((to_jsonb(c)-'collector_id'-'source_scope_digest'-'last_probe_at'-'checkpoint_kind')::text) FROM platform.resource_observation_coverage c") == before
    for table in ("job_templates","job_template_versions","notification_silences","notification_rule_links"):
        assert scalar("forward88_upgrade", "SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='platform."+table+"'::regclass") == "t"
    assert run("forward88_upgrade", 0) == 0 and version("forward88_upgrade") == 88
    report["cases"].append({"case":"upgrade80_to88_template_silence_rule_link_forced_RLS_legacy_coverage_preserved_retry","passed":True})
    state = json.loads(call(["docker", "inspect", name]).stdout)[0]
    assert state["HostConfig"]["NetworkMode"] == "none"
    report.update(status="passed", network="none", restrictedMigrationLogin=True, formalOpsctlBootstrap=True,
                  nativeArm64SQLRun=True, completedAt=datetime.datetime.now(datetime.timezone.utc).isoformat())
finally:
    if created:
        call(["docker", "rm", "-f", name])
    shutil.rmtree(private)
    report["testContainerRemoved"], report["privateMaterialsRemoved"] = created, True
    (out / "forward-migration-arm64.json").write_text(json.dumps(report, indent=2) + "\n")
print(json.dumps({"status":report["status"],"cases":report["cases"],"network":report.get("network"),"nativeArm64SQLRun":report.get("nativeArm64SQLRun")}))
