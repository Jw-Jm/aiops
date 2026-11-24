#!/usr/bin/env python3
"""Complete the single ARM64 release inventory using reviewed local inputs.

Run from the repository root after prepare-bundle-inputs.py and the offline
runtime rebuild. This prepares materials only; opsctl authenticates the result.
"""
import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess
import tarfile

import yaml

ROOT = Path.cwd()
OUT = ROOT / "artifacts/current-release/arm64-inputs"
RELEASE = OUT.parent
spec = json.loads((OUT / "build-spec.json").read_text())
assert spec["architecture"] == "linux/arm64"
module_spec = importlib.util.spec_from_file_location("prepare", ROOT / "test/fixtures/offline-core/prepare-bundle-inputs.py")
prepare = importlib.util.module_from_spec(module_spec)
module_spec.loader.exec_module(prepare)
prepare.OUT = OUT
prepare.REPOS["platform-web"] = "ops.local/platform-web"
catalog = {c["name"]: c for c in yaml.safe_load((ROOT / "bundle/component-catalog.yaml").read_text())["components"]}


def sha(path):
    with Path(path).open("rb") as stream:
        return "sha256:" + hashlib.file_digest(stream, "sha256").hexdigest()


def add(name, kind, version, payload, sbom, notices, filekind):
    assert name not in {m["name"] for m in spec["materials"]}, name
    payload_name = name + ".tar" if filekind == "source" else payload.name
    refs = [{"oci": "oci", "source": "sources", "binary": "binaries"}[filekind] + "/" + payload_name,
            "sbom/" + name + ".json", "licenses/" + name + ".txt"]
    for path, source, file_kind in zip(refs, [payload, sbom, notices], [filekind, "sbom", "license"]):
        assert source.is_file()
        spec["files"].append(dict(path=path, source=str(source.resolve()), kind=file_kind,
                                  digest=sha(source), size=source.stat().st_size))
    spec["materials"].append(dict(name=name, kind=kind, version=version, architecture="linux/arm64",
                                  digest=sha(payload), payloadRef=refs[0], sbomRef=refs[1],
                                  licenseRef=refs[2], installAfter=[]))


def scan(name, payload, oci=False):
    path = OUT / (name + ".spdx.json")
    result = subprocess.run([str(RELEASE / "tools/syft"), ("oci-archive:" if oci else "file:") + str(payload),
                             "-o", "spdx-json"], check=True, capture_output=True,
                            env={**prepare.ENV, "SYFT_CHECK_FOR_APP_UPDATE": "false"})
    path.write_bytes(result.stdout)
    assert json.loads(path.read_text())["spdxVersion"] == "SPDX-2.3"
    return path


def source_sbom(name, payload):
    path = OUT / (name + ".spdx.json")
    path.write_text(json.dumps(dict(spdxVersion="SPDX-2.3", dataLicense="CC0-1.0", SPDXID="SPDXRef-DOCUMENT",
        name=name, documentNamespace="https://ops.local/source/" + sha(payload).split(":")[1],
        creationInfo=dict(creators=["Tool: ops-current-release-inventory"], created="2026-11-20T00:00:00Z"),
        files=[dict(SPDXID="SPDXRef-Source", fileName=payload.name,
                    checksums=[dict(algorithm="SHA256", checksumValue=sha(payload).split(":")[1])],
                    licenseConcluded="NOASSERTION", licenseInfoInFiles=["NOASSERTION"],
                    copyrightText="Original publisher notices and exact dependency locks accompany the archive")])) + "\n")
    return path


web = RELEASE / "web-material.oci.tar"
if not web.exists():
    web, _, _ = prepare.export("platform-web", "ops.local/current/platform-web:1.0.0")
web_notices = OUT / "platform-web-notices.txt"
paths = set((ROOT / "third_party/licenses/sp08-web-npm").rglob("*"))
paths |= set((ROOT / "artifacts/current-release/web-context/licenses").rglob("*"))
web_notices.write_text("\n".join("===== " + str(p.relative_to(ROOT)) + " =====\n" + p.read_text(errors="replace")
                               for p in sorted(paths) if p.is_file()))
add("platform-web", "container-image", "1.0.0", web, scan("platform-web", web, True), web_notices, "oci")
web_source = RELEASE / "platform-web-source.tar"
add("platform-web-source", "source", "1.0.0", web_source, source_sbom("platform-web-source", web_source), web_notices, "source")

c = catalog["holmesgpt"]
investigator = RELEASE / "investigator/holmesgpt.oci.tar"
source = RELEASE / "investigator/python-runtime-source.tar"
assert sha(source) == c["correspondingSourceBundleSHA256"]
notices = OUT / "holmesgpt-notices.txt"
text = (ROOT / c["specialLicenseADR"]).read_text()
for notice in c["fileLicenses"]:
    path = ROOT / notice["path"]
    assert sha(path) == notice["digest"]
    text += "\n===== " + notice["path"] + " / " + notice["license"] + " =====\n" + path.read_text(errors="replace")
notices.write_text(text)
add("holmesgpt", "container-image", c["version"], investigator, scan("holmesgpt", investigator, True), notices, "oci")
add("holmesgpt-source", "source", c["version"], source, RELEASE / "investigator/sbom.cdx.json", notices, "source")

migration = RELEASE / "migration-rebuild-arm64/db-migrate"
admission = json.loads((ROOT / "third_party/admission/migration-tool-source.json").read_text())
assert sha(migration) == admission["binarySHA256"]
notices = OUT / "db-migrate-notices.txt"
prepare.first_party_notices(migration, notices)
add("db-migrate", "binary", admission["version"], migration, scan("db-migrate", migration), notices, "binary")
source = RELEASE / "migration-arm64/runtime-go-source.tar"
assert sha(source) == admission["sourceBundleSHA256"]
add("db-migrate-source", "source", admission["version"], source, source_sbom("db-migrate-source", source), notices, "source")

source = RELEASE / "runtime-arm64/platform-source.tar"
rebuild = json.loads((RELEASE / "runtime-arm64/offline-rebuild.json").read_text())
assert sha(source) == rebuild["platformSourceBundleSHA256"]
assert all(b["byteIdentical"] for b in rebuild["binaries"])
assert sha(OUT / "opsctl-binary") == next(b["sha256"] for b in rebuild["binaries"] if b["name"] == "opsctl")
add("opsctl-source", "source", "1.0.0", source, source_sbom("opsctl-source", source), OUT / "runtime-source-notices.txt", "source")
assert len({f["path"] for f in spec["files"]}) == len(spec["files"])
(OUT / "complete-build-spec.json").write_text(json.dumps(spec, indent=2) + "\n")
print(json.dumps(dict(materials=len(spec["materials"]), files=len(spec["files"]),
                      unpackedBytes=sum(f["size"] for f in spec["files"]), installation="pending")))
