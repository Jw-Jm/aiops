import { V12Modal, V12Drawer } from "../../components/v12/Layer";
import { PlusOutlined } from "@ant-design/icons";
import "./access-pages.css";
import { SourceConnectionEditor } from "../../features/sources/SourceConnectionEditor";
import { SourceRegistrationEditor } from "../../features/sources/SourceRegistrationEditor";
import { PermissionStatus } from "../../features/sources/PermissionStatus";
import { CollectionStatus } from "../../features/sources/CollectionStatus";
import { SourceStatusSummary } from "../../features/sources/SourceStatusSummary";
import { CredentialStatus } from "../../features/sources/CredentialStatus";
import {
  ExecutionProfilePreview,
  parseSignedProfile,
} from "./ExecutionProfilePreview";
import { PolicyImpactPreview, type ImpactReceipt } from "./PolicyImpactPreview";
import { type NativeWriteIntent } from "../../auth/NativeStepUpControl";
import {
  administrativeWrite,
  useNativeWriteProof,
} from "../../auth/useNativeWriteProof";
import { useAuth } from "../../auth/AuthProvider";
import { StepUpControl } from "../../auth/StepUpControl";
import { RegistryEditor } from "./RegistryEditor";
import { NotificationsPage } from "./NotificationsPage";
import { FullText } from "../../components/Details";
import { useQuery, useMutation } from "@tanstack/react-query";
import { useState, useEffect, useRef } from "react";
import {
  Tabs,
  Table,
  Button,
  Input,
  InputNumber,
  Select,
  Alert,
  Space,
} from "antd";
import { useNavigate, useSearchParams } from "react-router-dom";
import {
  getSourceRegistrations,
  getPolicyBundles,
  getExecutionProfiles,
  getClusters,
  updateSourceRegistration,
  rollbackSourceRegistration,
  rotateSourceCredential,
  publishPolicyBundle,
  createExecutionProfile,
  retireExecutionProfile,
} from "../../api/generated/platform";
import { checked, requestOptions, ApiError } from "../../api/client";
import { PageHeading } from "../../components/PageHeading";
import { QueryState } from "../../components/QueryState";
import { Details } from "../../components/Details";
import { Status } from "../../components/Status";
import { record, list, text, displayTime } from "../../components/data";
import { useClusterScope, useConfigDraft } from "../../app/ClusterContext";
import { Tag } from "antd";
const sourceNames: Record<string, string> = {
  kubernetes: "Kubernetes API",
  victoriametrics: "VictoriaMetrics",
  victorialogs: "VictoriaLogs",
  deepflow: "DeepFlow",
  redfish: "Redfish",
  ipmi: "IPMI",
  smart: "SMART",
  object_storage: "对象存储",
  model: "模型来源",
};
export function AdminPage({
  section,
}: {
  section:
    | "sources"
    | "policies"
    | "execution-profiles"
    | "deployment"
    | "notifications";
}) {
  const navigate = useNavigate();
  const { configClusterUid, configCandidates, configGeneration } =
    useClusterScope();
  const configCluster = configCandidates.find(
    (c) => c.clusterUid === configClusterUid,
  );
  const clusterScoped = section === "sources";
  const auth = useAuth();
  const [sourceBusy, setSourceBusy] = useState(false);
  const [search, setSearch] = useState("");
  const [sourceFilter, setSourceFilter] = useState("");
  const [sourceTypeFilter, setSourceTypeFilter] = useState("");
  const [appliedType, setAppliedType] = useState("");
  const [sourceEditor, setSourceEditor] = useState<
    "create" | "edit" | "connection"
  >();
  const [sourceAction, setSourceAction] = useState<
    "update" | "rollback" | "rotate"
  >("update");
  const [rotateAuthRef, setRotateAuthRef] = useState("");
  const [rotateRecorded, setRotateRecorded] = useState<number>();
  const [stepExpires, setStepExpires] = useState("");
  const [now, setNow] = useState(Date.now());
  const oidcReady = Date.parse(stepExpires) > now;
  const [rollbackRevision, setRollbackRevision] = useState(1);
  const [url, setUrl] = useSearchParams();
  const [selected, setSelected] = useState<Record<string, unknown>>();
  const [status, setStatus] = useState<"active" | "disabled">("disabled");
  const [revision, setRevision] = useState(1);
  const [draft, setDraft] = useState("");
  const [signer, setSigner] = useState("");
  const [signature, setSignature] = useState("");
  const [publishReceipt, setPublishReceipt] = useState<ImpactReceipt>();
  const publishStamp = JSON.stringify([draft, revision, signer, signature]);
  const clockExpiry = Math.max(
    Date.parse(stepExpires) || 0,
    publishReceipt?.expiresAt ?? 0,
  );
  useEffect(() => {
    if (!clockExpiry) return;
    setNow(Date.now());
    if (clockExpiry <= Date.now()) return;
    const timer = setInterval(() => {
      const current = Date.now();
      setNow(current);
      if (current >= clockExpiry) clearInterval(timer);
    }, 1000);
    return () => clearInterval(timer);
  }, [clockExpiry]);
  const sourceId = text(selected?.sourceRegistrationId ?? selected?.sourceId);
  const sourceIntent: NativeWriteIntent = {
    operation: "source_administration",
    target: { kind: "source_registration", registrationId: sourceId, revision },
    write:
      sourceAction === "update"
        ? {
            method: "PATCH",
            path: `/api/v1/admin/source-registrations/${sourceId}`,
            body: { expectedRevision: revision, status },
          }
        : sourceAction === "rollback"
          ? {
              method: "POST",
              path: `/api/v1/admin/source-registrations/${sourceId}/rollback`,
              body: {
                expectedRevision: revision,
                targetRevision: rollbackRevision,
              },
            }
          : {
              method: "POST",
              path: `/api/v1/admin/source-registrations/${sourceId}/rotate-credential`,
              body: { expectedRevision: revision, authRef: rotateAuthRef },
            },
  };
  const sourceProof = useNativeWriteProof(
    selected && section === "sources" ? sourceIntent : undefined,
    oidcReady,
  );
  const ready = sourceProof.ready;
  const sourceOptions = sourceProof.options;
  const publishReady =
    publishReceipt?.stamp === publishStamp && publishReceipt.expiresAt > now;
  const [content, setContent] = useState("");
  const [profileReviewed, setProfileReviewed] = useState<string>();
  const policyBody = {
    draftId: draft,
    expectedRevision: revision,
    signerKeyId: signer,
    signature,
  };
  const policyProof = useNativeWriteProof(
    section === "policies" && draft && signer && signature
      ? administrativeWrite(
          "registry_administration",
          "POST",
          "/api/v1/admin/policy-bundles:publish",
          policyBody,
        )
      : undefined,
    oidcReady,
  );
  let profileBody: ReturnType<typeof parseSignedProfile> | undefined;
  try {
    if (content) profileBody = parseSignedProfile(content);
  } catch {
    /* The preview reports invalid input. */
  }
  const profileProof = useNativeWriteProof(
    section === "execution-profiles" && profileBody
      ? administrativeWrite(
          "execution_profile_administration",
          "POST",
          "/api/v1/admin/execution-profiles",
          profileBody,
        )
      : undefined,
    oidcReady,
  );
  const retireProof = useNativeWriteProof(
    section === "execution-profiles" && selected
      ? administrativeWrite(
          "execution_profile_administration",
          "POST",
          `/api/v1/admin/execution-profiles/${text(selected.executionProfileId)}/versions/${Number(selected.version)}:retire`,
          undefined,
        )
      : undefined,
    oidcReady,
  );
  useConfigDraft(
    !!selected ||
      draft.trim().length > 0 ||
      content.trim().length > 0 ||
      !!publishReceipt,
  );
  useEffect(() => {
    setSelected(undefined);
    setRevision(1);
    setStatus("disabled");
    setDraft("");
    setSigner("");
    setSignature("");
    setPublishReceipt(undefined);
    setContent("");
    setProfileReviewed(undefined);
    setStepExpires("");
    setRotateAuthRef("");
    setRotateRecorded(undefined);
    setSourceEditor(undefined);
  }, [configClusterUid, configGeneration]);
  const createSourceIntent = useRef(false);
  useEffect(() => {
    if (url.get("action") === "new") createSourceIntent.current = true;
    if (section !== "sources" || !configCluster || !createSourceIntent.current)
      return;
    createSourceIntent.current = false;
    setSourceEditor("create");
    const next = new URLSearchParams(url);
    next.delete("action");
    setUrl(next, { replace: true });
  }, [section, url, configCluster?.clusterId, configGeneration, setUrl]);
  const cursor = url.get("cursor") || undefined;
  const query = useQuery({
    queryKey: ["admin", section, cursor, configClusterUid, configGeneration],
    enabled: !clusterScoped || !!configCluster?.clusterId,
    refetchInterval: section === "sources" ? 10_000 : false,
    queryFn: async ({ signal }) => {
      if (section === "sources" && configCluster?.clusterId) {
        let next: string | undefined;
        const all: unknown[] = [];
        do {
          const response = await checked(
            getSourceRegistrations(
              { limit: 100, cursor: next },
              requestOptions(signal),
            ),
          );
          const envelope = record(response);
          all.push(...list(envelope.data));
          const cursorValue = record(envelope.meta).nextCursor;
          next =
            typeof cursorValue === "string" && cursorValue
              ? cursorValue
              : undefined;
        } while (next && !signal.aborted);
        return {
          data: all.filter(
            (row) => text(record(row).clusterId) === configCluster.clusterId,
          ),
          meta: {},
        };
      }
      return section === "sources"
        ? checked(
            getSourceRegistrations(
              { limit: 50, cursor },
              requestOptions(signal),
            ),
          )
        : section === "policies"
          ? checked(
              getPolicyBundles({ limit: 50, cursor }, requestOptions(signal)),
            )
          : section === "execution-profiles"
            ? checked(
                getExecutionProfiles(
                  { limit: 50, cursor },
                  requestOptions(signal),
                ),
              )
            : checked(
                getClusters({ limit: 50, cursor }, requestOptions(signal)),
              );
    },
  });
  const rows = list(record(query.data).data).map(record);
  const nextCursorValue = record(record(query.data).meta).nextCursor;
  const nextCursor =
    typeof nextCursorValue === "string" && nextCursorValue
      ? nextCursorValue
      : undefined;
  const runtime = useQuery({
    queryKey: ["runtime-config"],
    enabled: section === "deployment",
    queryFn: async () => {
      const r = await fetch("/runtime-config.json", { cache: "no-store" });
      if (!r.ok) throw new Error("发行配置不可用");
      return r.json();
    },
  });
  const update = useMutation({
    mutationFn: () =>
      checked(
        updateSourceRegistration(
          text(selected?.sourceRegistrationId ?? selected?.sourceId),
          { expectedRevision: revision, status },
          sourceOptions(),
        ),
      ),
    onSuccess: () => {
      setSelected(undefined);
      void query.refetch();
    },
  });
  const rollback = useMutation({
    mutationFn: () =>
      checked(
        rollbackSourceRegistration(
          text(selected?.sourceRegistrationId ?? selected?.sourceId),
          { expectedRevision: revision, targetRevision: rollbackRevision },
          sourceOptions(),
        ),
      ),
    onSuccess: (response) => {
      const current = record(record(response).data);
      setSelected(current);
      setRevision(Number(current.revision));
      setStatus(current.status as "active" | "disabled");
      void query.refetch();
    },
  });
  const rotate = useMutation({
    mutationFn: () =>
      checked(
        rotateSourceCredential(
          text(selected?.sourceRegistrationId ?? selected?.sourceId),
          { expectedRevision: revision, authRef: rotateAuthRef },
          sourceOptions(),
        ),
      ),
    onSuccess: (response) => {
      const current = record(record(response).data);
      setSelected(current);
      setRevision(Number(current.revision));
      setRotateRecorded(
        Number(text(record(record(response).data).credentialRevision)) ||
          undefined,
      );
      setRotateAuthRef("");
      void query.refetch();
    },
  });
  const publish = useMutation({
    mutationFn: () => {
      if (!publishReady) throw new Error("请重新读取并核对发布影响");
      return checked(publishPolicyBundle(policyBody, policyProof.options()));
    },
    onSuccess: () => {
      setPublishReceipt(undefined);
      void query.refetch();
    },
  });
  const publishProfile = useMutation({
    mutationFn: () => {
      if (profileReviewed !== content) throw new Error("请先核对执行配置影响");
      return checked(
        createExecutionProfile(
          parseSignedProfile(content),
          profileProof.options(),
        ),
      );
    },
    onSuccess: () => {
      setProfileReviewed(undefined);
      void query.refetch();
    },
  });
  const retire = useMutation({
    mutationFn: () =>
      checked(
        retireExecutionProfile(
          text(selected?.executionProfileId),
          Number(selected?.version),
          retireProof.options(),
        ),
      ),
    onSuccess: () => void query.refetch(),
  });
  const selectedPanel =
    selected && !sourceEditor ? (
      <section
        className={section === "sources" ? "v12-source-check-panel" : "section"}
      >
        {section === "sources" ? (
          <>
            <h3>{text(selected.instanceKey)}</h3>
            <p className="muted">
              登记、连接、凭据、权限、采集与查询准入分别核验。
            </p>
            <div className="v12-source-proof-grid">
              <div>
                <h4>只读权限核验</h4>
                <PermissionStatus value={selected.permission} />
              </div>
              <div>
                <h4>凭据生效</h4>
                <CredentialStatus
                  value={selected.credential}
                  credentialRevision={selected.credentialRevision}
                />
              </div>
              <div>
                <h4>采集观测</h4>
                <CollectionStatus value={selected.collection} />
              </div>
              <div>
                <h4>只读查询准入</h4>
                {record(selected.queryCapability).verification === "verified"
                  ? "当前修订已核验"
                  : "尚无有效准入证明"}
              </div>
            </div>
            <details>
              <summary>查看登记信息</summary>
              <Details value={selected} />
            </details>
          </>
        ) : (
          <>
            <h3>已选择配置</h3>
            <Details value={selected} />
          </>
        )}
        {section === "sources" && (
          <>
            <h4>来源变更影响范围</h4>
            <Button onClick={() => setSourceEditor("connection")}>
              配置连接与凭据
            </Button>
            <Button onClick={() => setSourceEditor("edit")}>
              编辑来源范围
            </Button>
            <Details
              value={{
                scope: selected.dataScopeMapping,
                allowedSchemas: selected.allowedSchemas,
                backendLogicalId: selected.backendLogicalId,
              }}
            />
            <p>
              启停或回滚影响此来源后续采集与上述授权范围；既有 Evidence
              与审计记录保留。
            </p>
            {rotateRecorded !== undefined && (
              <Alert
                showIcon
                type="warning"
                title={`凭据轮换已登记（凭据修订 ${rotateRecorded}），尚未生效`}
                description="登记只更新引用与修订。请通过“配置连接与凭据”提交新材料；运行端会自动核对并装载，以“凭据生效”列为准，保存成功不代表采集已恢复。"
              />
            )}
          </>
        )}
        {section === "execution-profiles" && (
          <>
            <h4>执行配置作用域与引用</h4>
            <Details
              value={{
                scope: selected.scope ?? selected.allowedTargets,
                referenceCount: selected.referenceCount,
                referenceCountScope: selected.referenceCountScope,
              }}
            />
            <p>
              版本发布不替换既有版本；引用信息缺失不代表无人使用。退役时服务端仍校验实际引用和权限。
            </p>
          </>
        )}
        {section === "sources" && (
          <>
            <Space wrap className="status-note">
              <label>
                已读取的修订号 <InputNumber min={1} value={revision} disabled />
              </label>
              <Select
                aria-label="来源新状态"
                value={status}
                onChange={setStatus}
                options={[
                  { value: "active", label: "启用" },
                  { value: "disabled", label: "停用" },
                ]}
              />
              {auth.authMode === "native" ? (
                <Select
                  aria-label="待验证来源操作"
                  value={sourceAction}
                  onChange={setSourceAction}
                  options={[
                    { value: "update", label: "修改来源状态" },
                    { value: "rollback", label: "按修订号回滚" },
                    { value: "rotate", label: "轮换凭据引用" },
                  ]}
                />
              ) : null}
              <Button
                disabled={
                  !ready ||
                  (auth.authMode === "native" && sourceAction !== "update")
                }
                loading={update.isPending}
                onClick={() => update.mutate()}
              >
                保存来源状态
              </Button>
              <label>
                回滚到修订号{" "}
                <InputNumber
                  min={1}
                  value={rollbackRevision}
                  onChange={(v) => setRollbackRevision(v ?? 1)}
                />
              </label>
              <Button
                disabled={
                  !ready ||
                  rollbackRevision === revision ||
                  (auth.authMode === "native" && sourceAction !== "rollback")
                }
                loading={rollback.isPending}
                onClick={() => rollback.mutate()}
              >
                按修订号回滚来源
              </Button>
              <label>
                新凭据引用{" "}
                <Input
                  aria-label="新凭据引用 openbao://"
                  placeholder="openbao://kv/platform/sources/…"
                  value={rotateAuthRef}
                  onChange={(e) => setRotateAuthRef(e.target.value)}
                  style={{ width: 260 }}
                />
              </label>
              <Button
                disabled={
                  !ready ||
                  !rotateAuthRef.startsWith("openbao://") ||
                  rotateAuthRef === text(selected?.authRef) ||
                  (auth.authMode === "native" && sourceAction !== "rotate")
                }
                loading={rotate.isPending}
                onClick={() => rotate.mutate()}
              >
                登记凭据轮换
              </Button>
            </Space>
            {sourceProof.verification}
          </>
        )}
        {section === "execution-profiles" && (
          <>
            {retireProof.verification}
            <Button
              danger
              disabled={!retireProof.ready}
              loading={retire.isPending}
              onClick={() => retire.mutate()}
            >
              退役此精确版本
            </Button>
          </>
        )}
      </section>
    ) : null;
  return (
    <div className={section === "sources" ? "v12-access-page" : undefined}>
      <PageHeading
        title={section === "sources" ? "数据来源" : "平台管理"}
        description={
          section === "sources"
            ? "选择数据类型、连接名称和已保存的连接配置。"
            : "管理配置不赋予命令执行权限。更新使用已读取的 revision，发布需要可验证签名。"
        }
        extra={
          section === "sources" ? (
            <Button
              type="primary"
              icon={<PlusOutlined aria-hidden="true" />}
              disabled={!configCluster}
              onClick={() => setSourceEditor("create")}
            >
              添加数据来源
            </Button>
          ) : (
            <Tag color="geekblue">
              {clusterScoped
                ? `配置集群 · ${configCluster?.displayName || "未选择"}`
                : "租户级配置"}
            </Tag>
          )
        }
      />
      {section !== "sources" && (
        <Tabs
          activeKey={section}
          onChange={(v) => {
            const path: Record<string, string> = {
              sources: "/access/sources",
              policies: "/settings/policies",
              "execution-profiles": "/settings/execution",
              deployment: "/settings/deployment",
              audit: "/settings/audit",
            };
            navigate(path[v] || "/access/sources");
          }}
          items={[
            { key: "sources", label: "来源" },
            { key: "policies", label: "策略" },
            { key: "execution-profiles", label: "执行配置" },
            { key: "notifications", label: "通知路由" },
            { key: "deployment", label: "部署状态" },
            { key: "audit", label: "审计" },
          ]}
        />
      )}
      {section === "sources" &&
        sourceEditor &&
        sourceEditor !== "connection" &&
        configCluster &&
        (sourceEditor === "create" || selected) && (
          <V12Modal
            open
            title={sourceEditor === "create" ? "添加数据来源" : "编辑来源范围"}
            rootClassName="v12-access-layer"
            closeDisabled={sourceBusy}
            onClose={() => setSourceEditor(undefined)}
          >
            <SourceRegistrationEditor
              inLayer
              onBusy={setSourceBusy}
              key={
                sourceEditor +
                ":" +
                configCluster.clusterUid +
                ":" +
                (sourceEditor === "edit" ? sourceId + ":" + revision : "new")
              }
              cluster={configCluster}
              existing={sourceEditor === "edit" ? selected : undefined}
              done={(saved) => {
                if (sourceEditor === "create") {
                  setSelected(saved);
                  setRevision(Number(saved.revision));
                  setSourceEditor("connection");
                } else {
                  setSourceEditor(undefined);
                  setSelected(undefined);
                }
                void query.refetch();
              }}
              cancel={() => setSourceEditor(undefined)}
            />
          </V12Modal>
        )}
      {section === "sources" && sourceEditor === "connection" && selected && (
        <V12Modal
          open
          title="编辑连接"
          rootClassName="v12-access-layer"
          closeDisabled={sourceBusy}
          onClose={() => setSourceEditor(undefined)}
        >
          <SourceConnectionEditor
            inLayer
            onBusy={setSourceBusy}
            key={sourceId + ":" + revision}
            source={selected}
            done={() => {
              setSourceEditor(undefined);
              setSelected(undefined);
              void query.refetch();
            }}
            cancel={() => setSourceEditor(undefined)}
          />
        </V12Modal>
      )}
      {section === "sources" && (
        <p className="muted">
          登记启用不等于连接或准入通过。采集观测仅核对当前修订的 Kubernetes
          核心资源证明，不代表日志、指标、关系或查询准入已完成。
        </p>
      )}
      {section === "notifications" && <NotificationsPage />}
      {clusterScoped && !configCluster ? (
        <Alert
          type="info"
          showIcon
          title="请选择配置集群"
          description="数据来源按注册集群读取；未选择时不会展示其他集群的来源。"
        />
      ) : null}
      <section
        className={section === "sources" ? "v12-source-table-card" : "section"}
      >
        {section === "sources" && (
          <>
            <div className="v12-surface-head">
              <h2>数据连接</h2>
            </div>
            <form
              className="v12-access-toolbar"
              onSubmit={(e) => {
                e.preventDefault();
                setSourceFilter(search.trim());
                setAppliedType(sourceTypeFilter);
              }}
            >
              <Input
                type="search"
                aria-label="搜索来源"
                placeholder="连接名称或数据类型"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
              <Select
                aria-label="筛选来源类型"
                value={sourceTypeFilter}
                onChange={setSourceTypeFilter}
                options={[
                  { value: "", label: "全部类型" },
                  ...Object.entries(sourceNames).map(([value, label]) => ({
                    value,
                    label,
                  })),
                ]}
              />
              <Button htmlType="submit">筛选</Button>
              <Button
                type="text"
                onClick={() => {
                  setSearch("");
                  setSourceFilter("");
                  setSourceTypeFilter("");
                  setAppliedType("");
                }}
              >
                重置
              </Button>
            </form>
          </>
        )}
        <QueryState
          loading={query.isPending}
          error={query.error}
          retry={() => void query.refetch()}
          empty={rows.length === 0}
        >
          <Table
            rowKey={(r, i) =>
              text(
                r.sourceRegistrationId ??
                  r.sourceId ??
                  r.versionId ??
                  r.executionProfileId ??
                  r.clusterId ??
                  i,
              ) + text(r.version)
            }
            dataSource={
              section === "sources"
                ? rows.filter(
                    (r) =>
                      (!appliedType || r.sourceType === appliedType) &&
                      (text(r.instanceKey) + " " + text(r.sourceType))
                        .toLowerCase()
                        .includes(sourceFilter.toLowerCase()),
                  )
                : rows
            }
            pagination={false}
            scroll={{ x: 780 }}
            expandable={
              section === "sources"
                ? undefined
                : { expandedRowRender: (r) => <Details value={r} /> }
            }
            columns={[
              ...(section === "sources"
                ? [
                    {
                      title: "数据类型",
                      render: (_: unknown, r: Record<string, unknown>) =>
                        sourceNames[text(r.sourceType)] || text(r.sourceType),
                    },
                  ]
                : []),
              {
                title: section === "sources" ? "连接名称" : "配置名称",
                render: (_, r) => (
                  <Button
                    type="link"
                    onClick={() => {
                      setSelected(r);
                      setSourceEditor(undefined);
                      setRotateAuthRef("");
                      setRotateRecorded(undefined);
                      if (
                        section === "sources" &&
                        ["active", "disabled"].includes(text(r.status))
                      )
                        setStatus(r.status as "active" | "disabled");
                      setRevision(Number(r.revision ?? 1));
                    }}
                  >
                    {text(
                      r.name ??
                        r.logicalName ??
                        r.instanceKey ??
                        r.sourceId ??
                        r.sourceRegistrationId ??
                        r.executionProfileId ??
                        r.clusterId,
                    )}
                  </Button>
                ),
              },
              {
                title: section === "sources" ? "登记状态" : "状态",
                render: (_, r) =>
                  section === "sources" ? (
                    <SourceStatusSummary source={r} />
                  ) : (
                    <Status value={r.status ?? r.state ?? "unknown"} />
                  ),
              },
              ...(section === "sources"
                ? [
                    {
                      title: "最近观测",
                      render: (_: unknown, r: Record<string, unknown>) =>
                        record(r.collection).lastObservedAt
                          ? displayTime(record(r.collection).lastObservedAt)
                          : "尚无采集证明",
                    },
                    {
                      title: "操作",
                      render: (_: unknown, r: Record<string, unknown>) => (
                        <Space size={8}>
                          <Button
                            size="small"
                            type="text"
                            onClick={() => {
                              setSelected(r);
                              setRevision(Number(r.revision));
                              setSourceEditor(undefined);
                              setSourceAction("update");
                              setStatus(
                                r.status === "active" ? "active" : "disabled",
                              );
                            }}
                          >
                            检查连接
                          </Button>
                          <Button
                            size="small"
                            type="text"
                            onClick={() => {
                              setSelected(r);
                              setRevision(Number(r.revision));
                              setSourceEditor("connection");
                            }}
                          >
                            编辑连接
                          </Button>
                        </Space>
                      ),
                    },
                  ]
                : [
                    {
                      title: "版本 / 修订号",
                      render: (_: unknown, r: Record<string, unknown>) =>
                        text(r.version ?? r.versionNumber ?? r.revision),
                    },
                    {
                      title: "内容摘要（Digest）",
                      render: (_: unknown, r: Record<string, unknown>) => (
                        <FullText value={r.digest ?? r.profileDigest} />
                      ),
                    },
                  ]),
            ]}
          />
          {(section !== "sources" || cursor || nextCursor) && (
            <Space className="status-note">
              <Button disabled={!cursor} onClick={() => setUrl({})}>
                回到第一页
              </Button>
              <Button
                disabled={!nextCursor}
                onClick={() =>
                  setUrl({
                    cursor: nextCursor!,
                  })
                }
              >
                下一页
              </Button>
            </Space>
          )}
        </QueryState>
      </section>
      {section !== "deployment" && auth.authMode !== "native" && (
        <section className="section">
          <StepUpControl onReady={setStepExpires} />
        </section>
      )}
      {section === "sources"
        ? selectedPanel && (
            <V12Drawer
              open
              title="检查连接"
              onClose={() => {
                if (
                  !update.isPending &&
                  !rollback.isPending &&
                  !rotate.isPending
                )
                  setSelected(undefined);
              }}
            >
              {selectedPanel}
            </V12Drawer>
          )
        : selectedPanel}
      {section === "policies" && (
        <RegistryEditor
          selected={selected}
          ready={oidcReady}
          onChanged={() => void query.refetch()}
        />
      )}{" "}
      {section === "policies" && (
        <section className="section">
          <h3>发布已签名策略草稿</h3>
          <Alert
            showIcon
            type="warning"
            title="核对作用域和引用影响"
            description="发布只接受外部签名；私钥不进入浏览器。修订号冲突后需要重新读取草稿并重新核对。"
          />
          <div className="action-grid">
            <Input
              aria-label="策略 draftId"
              placeholder="已读取的草稿编号"
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
            />
            <InputNumber
              aria-label="策略 expectedRevision"
              min={1}
              value={revision}
              onChange={(v) => setRevision(v ?? 1)}
            />
            <Input
              aria-label="签名 key ID"
              placeholder="外部签名密钥编号"
              value={signer}
              onChange={(e) => setSigner(e.target.value)}
            />
            <Input
              aria-label="公开签名"
              placeholder="外部生成的公开签名"
              value={signature}
              onChange={(e) => setSignature(e.target.value)}
            />
          </div>
          <PolicyImpactPreview
            stamp={publishStamp}
            draftId={draft}
            expectedRevision={revision}
            onReviewed={setPublishReceipt}
          />
          {policyProof.verification}
          <Button
            disabled={
              !policyProof.ready ||
              !draft ||
              !signer ||
              !signature ||
              !publishReady
            }
            loading={publish.isPending}
            onClick={() => publish.mutate()}
          >
            发布已签名版本
          </Button>
        </section>
      )}
      {section === "execution-profiles" && (
        <section className="section">
          <h3>发布签名执行配置</h3>
          <p>
            上传公共 Contract 的 profile / signerKeyId / signature
            JSON；版本不可覆盖，不保存私钥或凭据。
          </p>
          <Input.TextArea
            aria-label="签名执行配置 JSON"
            rows={6}
            value={content}
            onChange={(e) => setContent(e.target.value)}
          />
          <ExecutionProfilePreview
            content={content}
            onReviewed={setProfileReviewed}
          />
          {profileProof.verification}
          <Button
            disabled={
              !profileProof.ready || !content || profileReviewed !== content
            }
            loading={publishProfile.isPending}
            onClick={() => publishProfile.mutate()}
          >
            发布精确配置版本
          </Button>
        </section>
      )}
      {section === "deployment" && (
        <section className="section">
          <h3>前端发行物与运行配置</h3>
          <QueryState loading={runtime.isPending} error={runtime.error}>
            <Details value={runtime.data} />
          </QueryState>
          <p className="status-note">
            摘要与签名取自部署提供的公开发行回执；未提供的值显示为缺失，不将
            Ready 当成业务验收。
          </p>
        </section>
      )}
      {[
        update.error,
        rollback.error,
        rotate.error,
        publish.error,
        publishProfile.error,
        retire.error,
      ]
        .filter(Boolean)
        .map((e, i) => (
          <div key={i}>
            <QueryState
              loading={false}
              error={e}
              retry={() => void query.refetch()}
            />
            {e instanceof ApiError && e.status === 409 && (
              <Alert
                showIcon
                type="warning"
                title="配置已被其他请求修改"
                description="重新加载最新版本并核对差异，再填写 expectedRevision；不会自动覆盖。"
              />
            )}
          </div>
        ))}
    </div>
  );
}
