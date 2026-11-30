#!/usr/bin/env python3
"""Build the project ledger from existing records without promoting their claims."""
import argparse
import csv
import hashlib
import io
import json
import re
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
UI = "docs/plans/ui-v12-replication-20261021"
SCOPE = "docs/plans/project-ledger-scope.json"
MATRIX = "docs/release/feature-matrix.json"
LICENSE = "docs/evidence/cluster-license-auto-unseal-20261125/acceptance-summary.json"
OUTPUT = "docs/release/project-ledger"
DIMENSIONS = ("visual", "interaction", "api", "persistence", "authorization", "live")


def read_json(path):
    return json.loads((ROOT / path).read_text(encoding="utf-8"))


def read_csv(name):
    with (ROOT / UI / name).open(encoding="utf-8-sig", newline="") as f:
        return list(csv.DictReader(f))


def indexed(rows, key):
    result = {row[key]: row for row in rows}
    if len(result) != len(rows):
        raise ValueError(f"duplicate {key}")
    return result


def split(value):
    return [item.strip() for item in value.split(";") if item.strip()]


def require(condition, message):
    if not condition:
        raise ValueError(message)


def link(path, label=None):
    return f"[{label or path}](../../{path})"


def attach_contract_owners(contracts, owner_snapshot, owner_source):
    owners = indexed(owner_snapshot["operations"], "contractId")
    require(set(owners) == set(contracts), "contract owner coverage mismatch")
    for cid, contract in contracts.items():
        owner = owners[cid]
        require((owner["method"], owner["path"], owner["technicalOwnerTask"]) ==
                (contract["method"], contract["path"], contract["primary_task"]),
                f"contract owner operation/task mismatch: {cid}")
        references = []
        for reference in owner["implementationReferences"]:
            path = ROOT / reference["path"]
            require(path.is_file(), f"missing contract owner reference: {cid}/{reference['path']}")
            references.append({**reference, "currentSourceMatchesSnapshot":
                               "sha256:" + hashlib.sha256(path.read_bytes()).hexdigest() == reference["sha256"]})
        contract.update(technicalOwnerTask=owner["technicalOwnerTask"],
                        ownerInventorySource=owner_source, ownerSnapshotAsOf=owner_snapshot["asOf"],
                        publicOperationDeclaredAtSnapshot=owner["publicOperationDeclared"],
                        implementationReferenceSnapshot=references,
                        ownerInventoryMeaning="technical_task_ownership_and_dated_source_snapshot_not_product_acceptance")
    return owners


def current_delivery(scope):
    sources = scope.get("currentDevelopmentDelivery")
    if sources is None:
        return None
    readiness = read_json(sources["readiness"])
    promotion = read_json(sources["promotion"])
    require(readiness["status"] == "passed_bounded_arm64_development_delivery",
            "current development delivery is not ready")
    require(promotion["status"] == "passed" and promotion["installablePayloadCount"] == 1,
            "current development package is not uniquely promoted")
    require(readiness["payloadDigest"] == promotion["currentPayloadDigest"],
            "current delivery evidence payload mismatch")
    require(all(report["productionQualified"] is False and report["mainRuntimeReplaced"] is False
                for report in (readiness, promotion)), "development delivery scope mismatch")
    return {"sources": sources, "readiness": readiness, "promotion": promotion,
            "meaning": "bounded_arm64_development_delivery_not_whole_product_or_historical40_reacceptance"}


def build():
    scope = read_json(SCOPE)
    matrix = read_json(MATRIX)
    definitions = indexed(read_csv("tasks.csv"), "task_id")
    progress = indexed(read_csv("task-progress.csv"), "task_id")
    slices = indexed(read_csv("slice-map.csv"), "slice_id")
    acceptance = indexed(read_csv("acceptance.csv"), "slice_id")
    contracts = indexed(read_csv("contracts.csv"), "contract_id")
    owner_source = scope["contractOwnerInventory"]
    owner_snapshot = read_json(owner_source)
    owners = attach_contract_owners(contracts, owner_snapshot, owner_source)
    license_report = read_json(LICENSE)
    modules = indexed(matrix["modules"], "id")
    indexed(matrix["requirements"], "id")
    require(set(definitions) == set(progress), "task definition/progress mismatch")
    require(set(slices) == set(acceptance), "slice mapping/acceptance mismatch")
    visiting, visited = set(), set()

    def visit(task_id):
        require(task_id in definitions, f"orphan task dependency: {task_id}")
        require(task_id not in visiting, f"task dependency cycle: {task_id}")
        if task_id in visited:
            return
        visiting.add(task_id)
        for dependency in split(definitions[task_id]["depends_on"]):
            visit(dependency)
        visiting.remove(task_id)
        visited.add(task_id)

    for task_id in definitions:
        visit(task_id)
    workstreams = scope["workstreams"]
    indexed(workstreams, "id")
    extensions = scope.get("internalContractExtensions", [])
    indexed(extensions, "id")
    for extension in extensions:
        for key in ("source", "owner", "evidence"):
            require((ROOT / extension[key]).is_file(), f"missing internal contract {extension['id']}/{key}")
        require(set(extension["workstreamIds"]) <= {w["id"] for w in workstreams}, "orphan internal contract workstream")
    require({m for w in workstreams for m in w["modules"]} == set(modules),
            "workstream module coverage mismatch")
    require({t for w in workstreams for t in w["tasks"]} == set(definitions),
            "workstream task coverage mismatch")

    def streams_for(module=None, task=None):
        return [w["id"] for w in workstreams
                if module in w["modules"] or task in w["tasks"]]

    def topic_tasks(stream_ids):
        return sorted({t for w in workstreams if w["id"] in stream_ids for t in w["tasks"]})

    requirements = []
    for row in matrix["requirements"]:
        module = modules[row["module"]]
        stream_ids = streams_for(module=row["module"])
        if row["development"] == "deferred" and "L18" not in stream_ids:
            stream_ids.append("L18")
        requirements.append({
            **row,
            "statusAuthority": MATRIX,
            "statusBasisDate": matrix["asOf"],
            "currentWholeRequirementAcceptance": "not_established_by_this_ledger",
            "workstreamIds": stream_ids,
            "relatedUiTaskIds": topic_tasks(stream_ids),
            "relationMeaning": "topic_navigation_not_requirement_equivalence_or_acceptance",
            "codeReferences": module["implementation"],
            "testReferences": module["tests"],
            "evidenceReferences": module["evidence"],
        })

    tasks = []
    for task_id, definition in definitions.items():
        row = progress[task_id]
        tasks.append({
            **definition,
            "planStatus": definition["status"],
            "status": row["status"],
            "statusAuthority": f"{UI}/task-progress.csv#{task_id}",
            "evidence": row["evidence"],
            "remaining": row["remaining"],
            "workstreamIds": streams_for(task=task_id),
            "sliceIds": [sid for sid, s in slices.items() if s["primary_task"] == task_id],
            "contractIds": [cid for cid, c in contracts.items() if c["primary_task"] == task_id],
            "currentWholeTaskAcceptance": "source_report_only_not_reexecuted",
        })

    slice_rows = []
    for slice_id, row in slices.items():
        result = acceptance[slice_id]
        require(row["primary_task"] in definitions, f"orphan slice task: {slice_id}")
        require(result["primary_task"] == row["primary_task"], f"slice owner mismatch: {slice_id}")
        for task in split(row["related_tasks"]):
            require(task in definitions, f"orphan related task: {slice_id}/{task}")
        for cid in split(row["contract_ids"]):
            require(cid in contracts, f"orphan slice contract: {slice_id}/{cid}")
        slice_rows.append({
            "id": slice_id, "title": row["name"], "route": row["route"],
            "module": row["module"], "primaryTask": row["primary_task"],
            "relatedTasks": split(row["related_tasks"]),
            "contractIds": split(row["contract_ids"]),
            "codeCandidates": split(row["existing_code_candidates"]),
            "prototypeReference": row["prototype_reference"],
            "baselineCapabilityAssessment": row["capability_assessment"],
            "dimensions": {d: result[d] for d in DIMENSIONS},
            "statusAuthority": f"{UI}/acceptance.csv#{slice_id}",
            "evidenceReferences": result["evidence_refs"],
            "chainEvidence": result["chain_evidence"],
            "currentReleaseAcceptance": "not_reexecuted",
        })
    for cid, row in contracts.items():
        require(row["primary_task"] in definitions, f"orphan contract task: {cid}")

    formal_docs = sorted(
        p for p in ROOT.parent.iterdir()
        if p.is_file() and re.match(r"(?:0[0-9]|10)-", p.name) and p.suffix == ".md"
    )
    require(len(formal_docs) == 11, "expected root formal documents 00 through 10")
    formal_plan = next(p for p in formal_docs if p.name.startswith("10-"))
    formal_tasks = [{"id": f"SP-{int(t.split('.')[0]):02d}/Task-{t}",
                     "title": title, "source": "../" + formal_plan.name,
                     "line": n,
                     "status": "requires_individual_crosscheck_not_inferred_from_checkboxes"}
                    for n, line in enumerate(formal_plan.read_text().splitlines(), 1)
                    if (match := re.match(r"### Task (\d+\.\d+)：(.+)", line))
                    for t, title in [match.groups()]]
    require(bool(formal_tasks), "formal tasks missing")
    stage_streams = {
        1:["L01","L17"], 2:["L04","L06","L09","L17","L18"],
        3:["L03","L04","L16"], 4:["L06","L07","L09"],
        5:["L09","L18"], 6:["L05","L10"], 7:["L11"],
        8:["L02","L03","L04","L06","L09","L10","L11"],
        9:["L01","L09","L16","L17","L18"],
    }
    for task in formal_tasks:
        task["workstreamIds"] = stage_streams[int(task["id"][3:5])]
        task["relationMeaning"] = "stage_topic_navigation_not_exact_completion_mapping"
        if task["id"] in ("SP-02/Task-2.6", "SP-05/Task-5.4"):
            task["status"] = "deferred_by_ADR_0008"
            task["workstreamIds"] = ["L18"]
        elif task["id"] == "SP-09/Task-9.7":
            task["status"] = "production_execution_deferred_registration_requires_crosscheck"
        elif task["id"] == "SP-05/Task-5.8":
            task["status"] = "runtime_disabled_existing_gain_decision_retained"
    for row in requirements:
        require((ROOT / row["requirementRef"]["path"]).is_file(),
                f"missing requirement document {row['id']}")

    handoff = "../KuberOps-V2.4-完整实施与开发交接-20261106.md"
    w_mapping = {"W00":["L03","L06"], "W10":["L09"], "W11":["L06","L09"],
                 "W12":["L09"], "W13":["L09"], "W20":["L10"],
                 "W30":["L11"], "W31":["L11"], "W40":["L16","L17"], "W90":["L18"]}
    work_packages = []
    for n, line in enumerate((ROOT / handoff).read_text().splitlines(), 1):
        match = re.match(r"## \d+\. (W\d+) · (.+)", line)
        if match:
            wid, title = match.groups()
            work_packages.append({"id":wid, "title":title, "source":handoff, "line":n,
                                  "workstreamIds":w_mapping[wid],
                                  "status":"specification_with_partial_historical_evidence_requires_crosscheck"})
    require({w["id"] for w in work_packages} == set(w_mapping), "handoff package mismatch")

    license_dir = Path(LICENSE).parent
    for case in license_report["cases"]:
        for evidence in case["evidence"]:
            require((ROOT / license_dir / evidence).is_file(), f"missing release evidence {evidence}")

    counts = {
        "additionalInternalContracts":len(scope.get("internalContractExtensions", [])),
        "contractTechnicalOwners":len({row["technicalOwnerTask"] for row in owners.values()}),
        "contractPublicDeclarationsAtOwnerSnapshot":sum(row["publicOperationDeclared"] for row in owners.values()),
        "contractMissingPublicOperationsAtOwnerSnapshot":sum(not row["publicOperationDeclared"] for row in owners.values()),
        "formalDocuments":len(formal_docs), "formalImplementationTasks":len(formal_tasks),
        "requirements":len(requirements), "modules":len(modules),
        "uiTasks":len(tasks), "uiSlices":len(slice_rows), "interfaceOperations":len(contracts),
        "handoffPackages":len(work_packages), "licenseAcceptanceCases":len(license_report["cases"]),
        "taskReportedStates":dict(Counter(t["status"] for t in tasks)),
        "historicalRequirementDevelopment":dict(Counter(r["development"] for r in requirements)),
        "sliceReportedDimensions":{d:dict(Counter(s["dimensions"][d] for s in slice_rows)) for d in DIMENSIONS},
        "interfaceBaselineStates":dict(Counter(c["status"] for c in contracts.values())),
        "localPrototypeSpecs":sum((ROOT.parent / s["prototypeReference"]).is_file() for s in slice_rows),
    }
    evidence_overlays = [
        {"path":"docs/evidence/batch1-pod-pull-service-endpoints-20261106/README.md", "workstreams":["L09"], "scope":"历史真实Kubernetes诊断；不等于所有黄金场景当前包重验"},
        {"path":"docs/evidence/batch1b-container-probe-rollout-scheduling-20261107/README.md", "workstreams":["L09"], "scope":"五类诊断历史充分/不足/恢复证据；OOM/探针仍为probable"},
        {"path":"docs/evidence/scope-history-combinations-20261109/README.md", "workstreams":["L03","L09","L10"], "scope":"历史范围/主体/来源版本组合；不是全量视觉通过"},
        {"path":"docs/evidence/incident-remediation-20261109/README.md", "workstreams":["L11"], "scope":"历史真实修改/回退/未知结果；不重发未知执行"},
        {"path":"docs/evidence/four-task-closure-20261110/README.md", "workstreams":["L09","L10","L11"], "scope":"四任务局部闭环，原文明确整项和HTML视觉未完成"},
        {"path":"docs/evidence/continuous-collection-20261123/README.md", "workstreams":["L06"], "scope":"历史持续采集；具体新环境结果以当前发行证据为准"},
        {"path":LICENSE, "workstreams":["L17"], "scope":"40项限定ARM64授权自动解封交付；材料级复用依据保留"},
    ]
    for overlay in evidence_overlays:
        require((ROOT / overlay["path"]).is_file(), f"missing overlay {overlay['path']}")

    ledger = {
        "schemaVersion":"project-ledger/v1", "asOf":scope["asOf"],
        "baselineCommit":scope["baselineCommit"], "mode":"repository_inventory_no_runtime_reexecution",
        "rules":scope["rules"], "counts":counts,
        "formalDocuments":["../" + p.name for p in formal_docs],
        "sourceRecords":[SCOPE,MATRIX,f"{UI}/tasks.csv",f"{UI}/task-progress.csv",
                         f"{UI}/slice-map.csv",f"{UI}/acceptance.csv",f"{UI}/contracts.csv",owner_source,handoff,LICENSE],
        "nextActions":[
            {"id":"NEXT-01","workstreams":["L01","L02"],"action":"按统一总账逐批核实当前源码与页面；为具体需求补精确任务/接口/验收对应，不将主题关联当等价映射。"},
            {"id":"NEXT-02","workstreams":["L04","L05"],"action":"先补数据来源和模型服务接入闭环，完成适用切片1:1和真实验证，模型仍未配置前保留待验。"},
            {"id":"NEXT-03","workstreams":["L06","L07","L08","L09","L10","L11"],"action":"贯通已实现主线，补业务服务及恢复判据；真实多来源、权限和故障场景逐批修复验收。"},
            {"id":"NEXT-04","workstreams":["L12","L13","L14","L15"],"action":"按依赖交付模板、巡检调度、通知和知识；每批同时完成页面与后端适用验收。"},
            {"id":"NEXT-05","workstreams":["L16","L17"],"action":"完成全平台质量门禁，将最终功能进入唯一发布包，验证ARM64离线安装/清理/重启及无多余服务。"}
        ],
        "knownDiscrepancies":[
            "接口清单实际179项，旧README仍写177；总账以contracts.csv实际记录为准。",
            "初始tasks.csv全部待实施；总账任务状态取task-progress.csv，不改写原方案。",
            "feature-matrix的2026-10-19状态保留；本总账日期不代表逐需求重新审计或验收。",
            "切片视觉按acceptance.csv记录汇总；已实测的像素失败不得继续登记为未测，其他维度局部passed保留原版本范围。",
            "后续安装/MFA/采集实测已覆盖部分旧待验描述；只关联新证据，不自动提升整个任务。",
            "合同技术责任任务已逐项登记；公共声明/源码入口是注明日期的快照，源文件变化单列，不等于运行验收。正式需求逐任务等价映射仍未闭合。"
        ],
        "workstreams":workstreams, "modules":matrix["modules"],
        "internalContractExtensions":scope.get("internalContractExtensions", []),
        "contractOwnerInventory":{"source":owner_source,"asOf":owner_snapshot["asOf"],"meaning":owner_snapshot["scope"]},
        "requirements":requirements, "uiTasks":tasks, "uiSlices":slice_rows,
        "interfaceOperations":list(contracts.values()), "formalImplementationTasks":formal_tasks,
        "handoffPackages":work_packages, "evidenceOverlays":evidence_overlays,
        "scopedReleaseAcceptance":license_report,
        "currentDevelopmentDelivery":current_delivery(scope),
    }
    return ledger


def render_markdown(data):
    c = data["counts"]
    lines = ["# 项目需求与进度总账", "", f"盘点日期：{data['asOf']}。源码基线：`{data['baselineCommit']}`。",
             "", "本总账是全项目入口，由现有记录汇总。汇总脚本读取已记录证据，不执行部署或测试；当前交付结论仅来自显式绑定的实测报告，不宣称全项目完成。",
             "", f"覆盖 {c['formalDocuments']} 份正式文档、{c['formalImplementationTasks']} 个正式实施任务、"
             f"{c['requirements']} 个需求条目、{c['modules']} 个模块、{c['uiTasks']} 个页面实施任务、"
             f"{c['uiSlices']} 个切片、{c['interfaceOperations']} 项接口操作、{c['handoffPackages']} 个后续交接工作包及"
             f"{c['licenseAcceptanceCases']} 项历史限定交付验收。不同粒度禁止相加计算完成率。",
             "", f"另登记新增内部合同 {c['additionalInternalContracts']} 项，与页面接口清单分开维护。",
             "", "- [完整结构化总账](project-ledger.json)：逐条保留来源、原状态、代码测试入口、关联和证据。",
             "- [可筛选明细CSV](project-ledger.csv)：用表格软件筛选记录类型、状态、任务和剩余动作。",
             "- " + link(SCOPE, "维护范围与工作流定义") + "；汇总脚本：" + link("scripts/build-project-ledger.py") + "。",
             "- " + link(data["contractOwnerInventory"]["source"], "接口技术责任与源码快照") +
             f"：{c['interfaceOperations']}项对应{c['contractTechnicalOwners']}个既有技术任务；"
             f"{c['contractPublicDeclarationsAtOwnerSnapshot']}项公共声明、{c['contractMissingPublicOperationsAtOwnerSnapshot']}项缺失"
             f"（{data['contractOwnerInventory']['asOf']}快照，非产品验收）。",
             "", "## 状态使用规则", ""]
    lines += [f"- {r}" for r in data["rules"]]
    lines += ["", "## 本次核对结果", ""]
    lines += [f"- {r}" for r in data["knownDiscrepancies"]]
    lines += ["", "任务表报告：" + "、".join(f"{k} {v}项" for k,v in c["taskReportedStates"].items()) + "。这是原任务表进度，不是全产品完成比例。",
              "", f"本地原型SPEC文件可定位 {c['localPrototypeSpecs']}/{c['uiSlices']}；文件存在不代表视觉通过。",
              "", "切片六维原记录：", ""]
    for dimension, values in c["sliceReportedDimensions"].items():
        lines.append(f"- {dimension}：" + "、".join(f"{k} {v}项" for k,v in values.items()) + "。")
    lines += ["", "## 剩余工作与推进顺序", "", "序号是依赖层次，不是日期承诺。页面还原随各功能同步验收，不集中留到最后。", ""]
    for w in data["workstreams"]:
        lines += [f"### {w['id']} · {w['title']}", "", f"状态：`{w['state']}`；顺序层次：{w['order']}。",
                  "", "剩余："+w["remaining"], "", "通过条件："+w["acceptance"],
                  "", "页面任务："+("、".join(w["tasks"]) or "无独立页面任务；保持延期登记")+"。", ""]
    lines += ["## 接续动作", ""]
    lines += [f"- **{a['id']}**（{'、'.join(a['workstreams'])}）：{a['action']}" for a in data["nextActions"]]
    lines += ["## 39项页面任务原进度", "", "定义来自初始方案，状态及剩余事项来自进度表。以下原文可能含旧环境描述，应结合新证据解释。", ""]
    for task in data["uiTasks"]:
        lines += [f"- **{task['task_id']} {task['name']}**：`{task['status']}`；"
                  f"主切片 {len(task['sliceIds'])}；接口 {len(task['contractIds'])}。"
                  + (task["remaining"] or "原进度表登记完成；不扩展为全产品通过。")]
    lines += ["", "## 可复用的新旧证据", "", "只复用被证明的具体范围，不重写原失败、旧摘要或历史环境。", ""]
    lines += ["- "+link(e["path"])+"："+e["scope"]+"。" for e in data["evidenceOverlays"]]
    release = data["scopedReleaseAcceptance"]
    lines += ["", "## 授权与自动恢复历史基线", "", f"平台版本 `{release['platformVersion']}`；架构 `{release['architecture']}`；载荷 `{release['payloadDigest']}`。",
              "", f"授权与自动恢复方案报告 {release['passed']}/{len(release['cases'])} 项通过。"
              "原安装和重启回执保留原摘要，按材料差异证明复用；未重新宣称新一轮清空安装或宿主机重启。"
              "当前模型待配置、AMD64延期；不等于完整1.0或生产放行。",
              ]
    delivery = data["currentDevelopmentDelivery"]
    if delivery:
        report = delivery["readiness"]
        lines += ["", "## 当前ARM64开发交付", "", f"载荷 `{report['payloadDigest']}`；唯一包位于 `{delivery['promotion']['canonicalPath']}`。",
                  "", "已通过范围：干净离线安装、真实来源及权限/历史归档、三类自动恢复和九十分钟采样观察。"
                  "六卷清空重装按未变安装器及三个Chart材料摘要复用；本候选未重做物理宿主机重启。",
                  "", "模型待配置，主环境未替换；不提升旧40项、全量页面、全产品或生产验收。",
                  "", link(delivery["sources"]["readiness"], "逐项门禁证据") + "；" +
                  link(delivery["sources"]["promotion"], "唯一包晋级记录") + "。"]
    lines += ["", "## 维护方法", "", "修改能力或完成验收时，先更新对应原始任务/需求/切片记录并附版本和证据，再更新范围定义及运行汇总脚本。"
              "如修改正式需求、延期或产品决策，必须先取得对应授权；本总账不能自行恢复范围。",
              "", "```sh", "python3 scripts/build-project-ledger.py", "python3 scripts/build-project-ledger.py --check", "```", "",
              "校验覆盖编号唯一、任务/切片/接口关联、工作流覆盖、正式文档、限定交付证据文件及生成内容一致性。"
              "这些结构检查不替代业务测试或证据真实性复审。", ""]
    return "\n".join(lines)


def render_csv(data):
    out = io.StringIO(newline="")
    fields = ["kind","id","title","workstreams","tasks","reported_development_or_status",
              "reported_verification","remaining_or_scope","source","evidence"]
    writer = csv.DictWriter(out, fieldnames=fields, lineterminator="\n")
    writer.writeheader()
    def write(kind, rid, title, **kw):
        writer.writerow({"kind":kind,"id":rid,"title":title,**kw})
    for w in data["workstreams"]:
        write("workstream",w["id"],w["title"],workstreams=w["id"],tasks=";".join(w["tasks"]),
              reported_development_or_status=w["state"],remaining_or_scope=w["remaining"],source=SCOPE)
    for r in data["requirements"]:
        write("requirement",r["id"],r["title"],workstreams=";".join(r["workstreamIds"]),
              reported_development_or_status=r["development"],reported_verification=r["verification"],
              remaining_or_scope=r["scopeNote"],source=f"{MATRIX}#{r['id']} (baseline {r['statusBasisDate']})",
              evidence=";".join(r["evidenceReferences"]))
    for t in data["uiTasks"]:
        write("ui_task",t["task_id"],t["name"],workstreams=";".join(t["workstreamIds"]),
              tasks=t["task_id"],reported_development_or_status=t["status"],
              remaining_or_scope=t["remaining"],source=t["statusAuthority"],evidence=t["evidence"])
    for s in data["uiSlices"]:
        write("ui_slice",s["id"],s["title"],tasks=s["primaryTask"],
              reported_verification=";".join(f"{k}={v}" for k,v in s["dimensions"].items()),
              remaining_or_scope="六维原证据范围保留；当前发布包未逐片重验",source=s["statusAuthority"],
              evidence=s["evidenceReferences"])
    for c in data["interfaceOperations"]:
        write("interface",c["contract_id"],c["method"]+" "+c["path"],tasks=c["primary_task"],
              reported_development_or_status=c["status"],remaining_or_scope=c["notes"],
              source=f"{UI}/contracts.csv#{c['contract_id']}")
    for c in data["internalContractExtensions"]:
        write("internal_contract",c["id"],c["title"],workstreams=";".join(c["workstreamIds"]),
              reported_development_or_status=c["status"],source=c["source"],evidence=c["evidence"])
    for kind, rows in [("formal_task",data["formalImplementationTasks"]),("handoff_package",data["handoffPackages"])]:
        for r in rows:
            write(kind,r["id"],r["title"],reported_development_or_status=r["status"],
                  workstreams=";".join(r.get("workstreamIds",[])),source=f"{r['source']}:{r['line']}")
    for case in data["scopedReleaseAcceptance"]["cases"]:
        write("scoped_license_case",case["id"],case["title"],workstreams="L17",reported_verification=case["status"],
              remaining_or_scope=case["note"],source=LICENSE,evidence=";".join(case["evidence"]))
    if delivery := data["currentDevelopmentDelivery"]:
        write("current_development_delivery",delivery["readiness"]["payloadDigest"],"ARM64限定开发交付",workstreams="L17",
              reported_verification=delivery["readiness"]["status"],remaining_or_scope=delivery["meaning"],
              source=delivery["sources"]["readiness"],evidence=delivery["sources"]["promotion"])
    return "\ufeff" + out.getvalue()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check",action="store_true",help="validate without writing")
    args = parser.parse_args()
    data = build()
    outputs = {f"{OUTPUT}.json":json.dumps(data,ensure_ascii=False,indent=2)+"\n",
               f"{OUTPUT}.md":render_markdown(data), f"{OUTPUT}.csv":render_csv(data)}
    stale = []
    for name, content in outputs.items():
        path = ROOT / name
        if args.check:
            if not path.exists() or path.read_bytes() != content.encode("utf-8"):
                stale.append(name)
        else:
            path.write_bytes(content.encode("utf-8"))
    require(not stale,"ledger output stale: " + ", ".join(stale))
    print(json.dumps({"status":"passed","mode":"check" if args.check else "build",
                      "counts":data["counts"]},ensure_ascii=False))


if __name__ == "__main__":
    main()
