import { useQuery, useMutation } from "@tanstack/react-query";
import {
  cloneElement,
  useEffect,
  useId,
  useState,
  type ReactElement,
  type ReactNode,
} from "react";
import { Alert, Button, Input, Select, Space } from "antd";
import {
  getBusinessServices,
  getNotificationChannels,
  getNotificationDeliveries,
  getNotificationRoutes,
  getNotificationSilences,
  getNotificationRuleLinks,
  getNotificationSuppressions,
  createNotificationChannel,
  updateNotificationChannel,
  createNotificationRoute,
  createNotificationSilence,
  updateNotificationSilence,
  endNotificationSilence,
  createNotificationRuleLink,
  updateNotificationRuleLink,
  testNotificationChannel,
  retryNotificationDelivery,
} from "../../api/generated/platform";
import { type NativeWriteIntent } from "../../auth/NativeStepUpControl";
import {
  administrativeWrite,
  useNativeWriteProof,
} from "../../auth/useNativeWriteProof";
import { useAuth } from "../../auth/AuthProvider";
import { StepUpControl } from "../../auth/StepUpControl";
import { checked, requestOptions } from "../../api/client";
import { PageHeading } from "../../components/PageHeading";
import { QueryState } from "../../components/QueryState";
import { Details } from "../../components/Details";
import { Status } from "../../components/Status";
import { DataTable } from "../../components/v12/primitives";
import { record, text, displayTime } from "../../components/data";
import { useOperationalCluster } from "../../app/ClusterContext";
import { V12Modal } from "../../components/v12/Layer";
import { Note } from "../../components/v12/primitives";
import "./notifications.css";

const stateLabels: Record<string, string> = {
  delivered: "已确认送达",
  failed: "投递失败",
  unknown: "结果未知（未确认为送达或失败）",
  pending: "待投递",
};

// A silence's dispatch relevance comes from its window, not only its status:
// pending windows do not match yet, expired ones stop matching on their own.
function silenceState(row: Record<string, unknown>, now: number): string {
  if (text(row.status) === "ended") return "已结束";
  const start = Date.parse(text(row.startsAt));
  const end = Date.parse(text(row.endsAt));
  if (!Number.isFinite(start) || !Number.isFinite(end)) return "未知";
  if (now < start) return "未开始";
  if (now >= end) return "已到期";
  return "生效中";
}

function silenceStateValue(state: string): string {
  return state === "生效中"
    ? "healthy"
    : state === "未知"
      ? "unknown"
      : "default";
}

// The page edits windows in UTC+08:00 like the event pages and submits
// absolute instants; the server stores and evaluates timestamptz.
function localInputToInstant(raw: string): string {
  const at = Date.parse(raw + "+08:00");
  return raw && Number.isFinite(at) ? new Date(at).toISOString() : "";
}

type NotificationView = "channels" | "silences" | "rules";
type Dialog = {
  kind:
    | "channel-create"
    | "channel-edit"
    | "test"
    | "retry"
    | "route-create"
    | "silence-create"
    | "silence-adjust"
    | "silence-end"
    | "rule-create"
    | "rule-detail"
    | "rule-toggle";
  row?: Record<string, unknown>;
};
function Field({
  label,
  children,
}: {
  label: string;
  children: ReactElement<{ id?: string }>;
}) {
  const id = useId();
  return (
    <div className="v12-notification-field">
      <label htmlFor={id}>{label}</label>
      {cloneElement(children, { id })}
    </div>
  );
}
function EmptyNotice({
  title,
  description,
}: {
  title: string;
  description: string;
}) {
  return (
    <div className="v12-notification-empty">
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.55"
        aria-hidden="true"
      >
        <circle cx="10" cy="10" r="6" />
        <path d="m15 15 6 6" />
      </svg>
      <h3>{title}</h3>
      <p>{description}</p>
    </div>
  );
}
function NotificationWrite({
  title,
  intent,
  oidcReady,
  label,
  loading,
  onReady,
  onClose,
  validate,
  children,
}: {
  title: string;
  intent: NativeWriteIntent;
  oidcReady: boolean;
  label: string;
  loading: boolean;
  onReady: (options: RequestInit) => void;
  onClose: () => void;
  validate?: () => string | undefined;
  children: ReactNode;
}) {
  const proof = useNativeWriteProof(intent, oidcReady),
    [error, setError] = useState("");
  const stamp = JSON.stringify(intent);
  useEffect(() => setError(""), [stamp]);
  return (
    <V12Modal
      open
      title={title}
      onClose={onClose}
      rootClassName="v12-notification-layer"
      closeDisabled={loading}
      footer={
        <div className="v12-layer-footer">
          <Button disabled={loading} onClick={onClose}>
            取消
          </Button>
          <Button
            type="primary"
            loading={loading}
            disabled={!validate?.() && !proof.ready}
            onClick={() => {
              const invalid = validate?.();
              if (invalid) {
                setError(invalid);
                return;
              }
              if (!proof.ready) {
                setError("请先验证本次操作。");
                return;
              }
              setError("");
              onReady(proof.options());
            }}
          >
            {label}
          </Button>
        </div>
      }
    >
      <div className="v12-notification-form">
        {children}
        {error && (
          <div className="v12-notification-validation" role="alert">
            {error}
          </div>
        )}
        {proof.verification}
      </div>
    </V12Modal>
  );
}
const scopeLabel = (row: Record<string, unknown>) =>
  [
    text(row.clusterUid),
    row.namespace ? text(row.namespace) : "全部命名空间",
    row.resourceCanonicalId ? text(row.resourceCanonicalId) : "全部资源",
  ].join(" · ");

export function NotificationsPage({
  embedded = false,
  view,
}: { embedded?: boolean; view?: NotificationView } = {}) {
  const auth = useAuth();
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const [channelStatus, setChannelStatus] = useState<"active" | "disabled">(
    "active",
  );
  const closeDialog = () => {
    setDialog(null);
    setChannelEndpoint("");
  };
  const { clusterUid } = useOperationalCluster();
  const [stepExpires, setStepExpires] = useState("");
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const oidcReady = Date.parse(stepExpires) > now;
  const [channelName, setChannelName] = useState("");
  const [channelEndpoint, setChannelEndpoint] = useState("");
  const [routeService, setRouteService] = useState("");
  const [routeChannel, setRouteChannel] = useState("");
  const [routeSeverity, setRouteSeverity] = useState<string[]>(["warning"]);
  const [silenceName, setSilenceName] = useState("");
  const [silenceCluster, setSilenceCluster] = useState("");
  const [silenceNamespace, setSilenceNamespace] = useState("");
  const [silenceResource, setSilenceResource] = useState("");
  const [silenceStart, setSilenceStart] = useState("");
  const [silenceEnd, setSilenceEnd] = useState("");
  const [silenceReason, setSilenceReason] = useState("");
  const [adjustEnds, setAdjustEnds] = useState<Record<string, string>>({});
  const [linkName, setLinkName] = useState("");
  const [linkMode, setLinkMode] = useState<"rule_id" | "rule_family">(
    "rule_id",
  );
  const [linkIdentity, setLinkIdentity] = useState("");
  const [linkCluster, setLinkCluster] = useState("");
  const [linkNamespace, setLinkNamespace] = useState("");
  const [linkResource, setLinkResource] = useState("");

  const channels = useQuery({
    queryKey: ["notification-channels"],
    queryFn: ({ signal }) =>
      checked(getNotificationChannels(requestOptions(signal))),
  });
  const routes = useQuery({
    queryKey: ["notification-routes"],
    queryFn: ({ signal }) =>
      checked(getNotificationRoutes(requestOptions(signal))),
  });
  const deliveries = useQuery({
    queryKey: ["notification-deliveries"],
    refetchInterval: 10_000,
    queryFn: ({ signal }) =>
      checked(getNotificationDeliveries(undefined, requestOptions(signal))),
  });
  const silences = useQuery({
    queryKey: ["notification-silences"],
    refetchInterval: 10_000,
    queryFn: ({ signal }) =>
      checked(getNotificationSilences(requestOptions(signal))),
  });
  const ruleLinks = useQuery({
    queryKey: ["notification-rule-links"],
    queryFn: ({ signal }) =>
      checked(getNotificationRuleLinks(requestOptions(signal))),
  });
  const suppressions = useQuery({
    queryKey: ["notification-suppressions"],
    refetchInterval: 10_000,
    queryFn: ({ signal }) =>
      checked(getNotificationSuppressions(undefined, requestOptions(signal))),
  });
  const services = useQuery({
    queryKey: ["notification-services", clusterUid],
    enabled: !!clusterUid,
    queryFn: async ({ signal }) => {
      let next: string | undefined;
      const all: unknown[] = [];
      do {
        const response = await checked(
          getBusinessServices(
            { clusterUid, limit: 100, cursor: next },
            requestOptions(signal),
          ),
        );
        const envelope = record(response);
        all.push(...(envelope.data as unknown[]));
        next = record(envelope.meta).nextCursor as string | undefined;
      } while (next);
      return all.map(record);
    },
  });

  const editChannelBody = {
    expectedRevision: Number(dialog?.row?.revision),
    status: channelStatus,
    ...(channelEndpoint ? { endpoint: channelEndpoint } : {}),
  };
  const editChannel = useMutation({
    mutationFn: (options: RequestInit) =>
      checked(
        updateNotificationChannel(
          String(dialog?.row?.channelId),
          editChannelBody,
          options,
        ),
      ),
    onSuccess: () => {
      closeDialog();
      void channels.refetch();
    },
  });
  const channelBody = { name: channelName, endpoint: channelEndpoint };
  const createChannel = useMutation({
    mutationFn: (options: RequestInit | undefined) =>
      checked(
        createNotificationChannel(
          { name: channelName, endpoint: channelEndpoint },
          options,
        ),
      ),
    onSuccess: () => {
      closeDialog();
      setChannelName("");
      setChannelEndpoint("");
      void channels.refetch();
      void routes.refetch();
    },
  });
  const routeBody = {
    serviceId: routeService,
    channelId: routeChannel,
    severity: routeSeverity,
  };
  const createRoute = useMutation({
    mutationFn: (options: RequestInit | undefined) =>
      checked(
        createNotificationRoute(
          {
            serviceId: routeService,
            channelId: routeChannel,
            severity: routeSeverity as ("critical" | "warning" | "info")[],
          },
          options,
        ),
      ),
    onSuccess: () => {
      closeDialog();
      setRouteService("");
      setRouteChannel("");
      void routes.refetch();
    },
  });
  const testChannel = useMutation({
    mutationFn: (input: { channelId: string; options?: RequestInit }) =>
      checked(testNotificationChannel(input.channelId, input.options)),
    onSuccess: () => {
      closeDialog();
      void deliveries.refetch();
    },
  });
  const retry = useMutation({
    mutationFn: (input: { deliveryId: string; options?: RequestInit }) =>
      checked(retryNotificationDelivery(input.deliveryId, input.options)),
    onSuccess: () => {
      closeDialog();
      void deliveries.refetch();
    },
  });
  const silenceBody = {
    name: silenceName,
    clusterUid: silenceCluster,
    namespace: silenceNamespace,
    resourceCanonicalId: silenceResource,
    startsAt: localInputToInstant(silenceStart),
    endsAt: localInputToInstant(silenceEnd),
    reason: silenceReason,
  };
  const createSilence = useMutation({
    mutationFn: (options: RequestInit | undefined) =>
      checked(createNotificationSilence(silenceBody, options)),
    onSuccess: () => {
      closeDialog();
      setSilenceName("");
      setSilenceNamespace("");
      setSilenceResource("");
      setSilenceStart("");
      setSilenceEnd("");
      setSilenceReason("");
      void silences.refetch();
    },
  });
  const adjustSilence = useMutation({
    mutationFn: (input: {
      silenceId: string;
      revision: number;
      endsAt: string;
      options?: RequestInit;
    }) =>
      checked(
        updateNotificationSilence(
          input.silenceId,
          { expectedRevision: input.revision, endsAt: input.endsAt },
          input.options,
        ),
      ),
    onSuccess: () => {
      closeDialog();
      void silences.refetch();
    },
  });
  const endSilence = useMutation({
    mutationFn: (input: {
      silenceId: string;
      revision: number;
      options?: RequestInit;
    }) =>
      checked(
        endNotificationSilence(
          input.silenceId,
          { expectedRevision: input.revision },
          input.options,
        ),
      ),
    onSuccess: () => {
      closeDialog();
      void silences.refetch();
    },
  });
  const linkBody = {
    name: linkName,
    matchMode: linkMode,
    ruleIdentity: linkIdentity,
    clusterUid: linkCluster,
    namespace: linkNamespace,
    resourceCanonicalId: linkResource,
  };
  const createLink = useMutation({
    mutationFn: (options: RequestInit | undefined) =>
      checked(createNotificationRuleLink(linkBody, options)),
    onSuccess: () => {
      closeDialog();
      setLinkName("");
      setLinkIdentity("");
      setLinkNamespace("");
      setLinkResource("");
      void ruleLinks.refetch();
    },
  });
  const toggleLink = useMutation({
    mutationFn: (input: {
      ruleLinkId: string;
      revision: number;
      status: "active" | "disabled";
      options?: RequestInit;
    }) =>
      checked(
        updateNotificationRuleLink(
          input.ruleLinkId,
          {
            expectedRevision: input.revision,
            status: input.status,
          },
          input.options,
        ),
      ),
    onSuccess: () => {
      closeDialog();
      void ruleLinks.refetch();
    },
  });
  const channelRows = ((channels.data?.data ?? []) as unknown[]).map(record);
  const routeRows = ((routes.data?.data ?? []) as unknown[]).map(record);
  const deliveryRows = ((deliveries.data?.data ?? []) as unknown[]).map(record);
  const silenceRows = ((silences.data?.data ?? []) as unknown[]).map(record);
  const linkRows = ((ruleLinks.data?.data ?? []) as unknown[]).map(record);
  const suppressionRows = ((suppressions.data?.data ?? []) as unknown[]).map(
    record,
  );
  const errors = [
    channels.error,
    routes.error,
    deliveries.error,
    silences.error,
    ruleLinks.error,
    suppressions.error,
  ].filter(Boolean);

  const openDialog = (kind: Dialog["kind"], row?: Record<string, unknown>) => {
    setChannelEndpoint("");
    setChannelName(kind === "channel-edit" ? text(row?.name) : "");
    setChannelStatus(row?.status === "disabled" ? "disabled" : "active");
    if (kind === "route-create") {
      setRouteService("");
      setRouteChannel("");
      setRouteSeverity(["warning"]);
    }
    if (kind === "silence-create") {
      setSilenceName("");
      setSilenceCluster(clusterUid || "");
      setSilenceNamespace("");
      setSilenceResource("");
      setSilenceStart("");
      setSilenceEnd("");
      setSilenceReason("");
    }
    if (kind === "rule-create") {
      setLinkName("");
      setLinkMode("rule_id");
      setLinkIdentity("");
      setLinkCluster(clusterUid || "");
      setLinkNamespace("");
      setLinkResource("");
    }
    setDialog({ kind, row });
  };
  const intent = (method: string, path: string, body: unknown) =>
    administrativeWrite("notification_administration", method, path, body);
  const operationError =
    createChannel.error ??
    editChannel.error ??
    createRoute.error ??
    testChannel.error ??
    retry.error ??
    createSilence.error ??
    adjustSilence.error ??
    endSilence.error ??
    createLink.error ??
    toggleLink.error;
  const show = (key: NotificationView) => !view || view === key;
  const row = dialog?.row || {},
    nextStatus = row.status === "active" ? "disabled" : "active";
  const title = dialog
    ? {
        "channel-create": "添加通知通道",
        "channel-edit": "编辑通知通道",
        test: "测试通知投递",
        retry: "重试通知投递",
        "route-create": "新建通知路由",
        "silence-create": "新建静默窗口",
        "silence-adjust": "调整静默结束时间",
        "silence-end": "结束静默窗口",
        "rule-create": "关联告警规则",
        "rule-detail": "规则关联详情",
        "rule-toggle":
          nextStatus === "disabled" ? "停用规则关联" : "启用规则关联",
      }[dialog.kind]
    : "";
  const panel = (heading: string, action: ReactNode, children: ReactNode) => (
    <section className="v12-notification-card">
      <header className="v12-notification-card-head">
        <h2>{heading}</h2>
        {action}
      </header>
      {children}
    </section>
  );
  const proofProps = { oidcReady, onClose: closeDialog, title };
  return (
    <div className="v12-notifications">
      {!embedded && (
        <PageHeading
          title="通知路由与投递"
          description="端点密封保存，仅回显摘要。未知结果需先核对接收端，必要时显式重试。"
        />
      )}
      {errors.length > 0 && (
        <QueryState
          loading={false}
          error={errors[0]}
          retry={() => {
            void channels.refetch();
            void routes.refetch();
            void deliveries.refetch();
            void silences.refetch();
            void ruleLinks.refetch();
            void suppressions.refetch();
          }}
        />
      )}
      {show("channels") && (
        <>
          {panel(
            "通知通道",
            <Button type="primary" onClick={() => openDialog("channel-create")}>
              添加通道
            </Button>,
            <QueryState loading={channels.isPending} error={channels.error}>
              {channelRows.length === 0 ? (
                <EmptyNotice
                  title="尚无通知通道"
                  description="添加明确的 HTTPS 接收端；凭据密封保存，不能从页面取回。"
                />
              ) : (
                <DataTable
                  rowKey={(r) => text(r.channelId)}
                  dataSource={channelRows}
                  pagination={false}
                  columns={[
                    {
                      title: "通道",
                      render: (_, r) => <strong>{text(r.name)}</strong>,
                    },
                    {
                      title: "凭据",
                      render: (_, r) => (
                        <div>
                          密封保存 · 不回显
                          <div className="v12-event-meta">
                            {text(r.endpointDigest)}
                          </div>
                        </div>
                      ),
                    },
                    {
                      title: "状态",
                      render: (_, r) => <Status value={r.status} />,
                    },
                    {
                      title: "操作",
                      render: (_, r) => (
                        <Space>
                          <Button
                            type="link"
                            onClick={() => openDialog("channel-edit", r)}
                          >
                            编辑
                          </Button>
                          <Button
                            type="link"
                            onClick={() => openDialog("test", r)}
                          >
                            测试投递
                          </Button>
                        </Space>
                      ),
                    },
                  ]}
                />
              )}
            </QueryState>,
          )}
          {panel(
            "通知路由",
            <Button type="primary" onClick={() => openDialog("route-create")}>
              新建路由
            </Button>,
            <QueryState loading={routes.isPending} error={routes.error}>
              {routeRows.length === 0 ? (
                <EmptyNotice
                  title="尚无通知路由"
                  description="派发时按业务服务的当前归属与权限解析资源范围。"
                />
              ) : (
                <DataTable
                  rowKey={(r) => text(r.routeId)}
                  dataSource={routeRows}
                  pagination={false}
                  expandable={{
                    expandedRowRender: (r) => <Details value={r} />,
                  }}
                  columns={[
                    { title: "业务服务", render: (_, r) => text(r.serviceId) },
                    { title: "通道", render: (_, r) => text(r.channelId) },
                    {
                      title: "严重度",
                      render: (_, r) =>
                        ((r.severity as string[]) ?? []).join("、"),
                    },
                    {
                      title: "状态",
                      render: (_, r) => <Status value={r.status} />,
                    },
                  ]}
                />
              )}
            </QueryState>,
          )}
          {panel(
            "投递回执",
            null,
            <QueryState loading={deliveries.isPending} error={deliveries.error}>
              {deliveryRows.length === 0 ? (
                <EmptyNotice
                  title="没有投递记录"
                  description="受控测试和实际故障通知分开记录；未知不等于失败或送达。"
                />
              ) : (
                <DataTable
                  rowKey={(r) => text(r.deliveryId)}
                  dataSource={deliveryRows}
                  pagination={false}
                  expandable={{
                    expandedRowRender: (r) => <Details value={r} />,
                  }}
                  columns={[
                    {
                      title: "类型",
                      render: (_, r) =>
                        r.kind === "controlled_test" ? "受控测试" : "故障开启",
                    },
                    {
                      title: "结果",
                      render: (_, r) => (
                        <Status
                          value={
                            r.state === "delivered"
                              ? "healthy"
                              : r.state === "unknown"
                                ? "unknown"
                                : "unhealthy"
                          }
                        />
                      ),
                    },
                    {
                      title: "结果说明",
                      render: (_, r) =>
                        stateLabels[text(r.state)] ?? "未读取回执",
                    },
                    { title: "尝试", render: (_, r) => text(r.attempt) },
                    {
                      title: "响应摘要",
                      render: (_, r) => text(r.responseSummary),
                    },
                    {
                      title: "派发时间",
                      render: (_, r) => displayTime(r.dispatchedAt),
                    },
                    {
                      title: "操作",
                      render: (_, r) => (
                        <Button onClick={() => openDialog("retry", r)}>
                          重试投递
                        </Button>
                      ),
                    },
                  ]}
                />
              )}
            </QueryState>,
          )}
        </>
      )}
      {show("silences") &&
        panel(
          "静默与维护窗口",
          <Button type="primary" onClick={() => openDialog("silence-create")}>
            新建静默窗口
          </Button>,
          <QueryState loading={silences.isPending} error={silences.error}>
            {silenceRows.length === 0 ? (
              <EmptyNotice
                title="尚无静默窗口"
                description="限定目标、时间与原因；静默影响选定通知链路，不改变来源告警。"
              />
            ) : (
              <DataTable
                rowKey={(r) => text(r.silenceId)}
                dataSource={silenceRows}
                pagination={false}
                columns={[
                  { title: "名称", render: (_, r) => text(r.name) },
                  { title: "范围", render: (_, r) => scopeLabel(r) },
                  {
                    title: "开始（UTC+08:00）",
                    render: (_, r) => displayTime(r.startsAt),
                  },
                  {
                    title: "结束（UTC+08:00）",
                    render: (_, r) => displayTime(r.endsAt),
                  },
                  {
                    title: "状态",
                    render: (_, r) => (
                      <Status
                        value={silenceStateValue(silenceState(r, now))}
                        label={silenceState(r, now)}
                      />
                    ),
                  },
                  {
                    title: "操作",
                    render: (_, r) => (
                      <Space>
                        <Button
                          disabled={r.status === "ended"}
                          onClick={() => openDialog("silence-adjust", r)}
                        >
                          调整结束时间
                        </Button>
                        <Button
                          disabled={r.status === "ended"}
                          onClick={() => openDialog("silence-end", r)}
                        >
                          结束静默
                        </Button>
                      </Space>
                    ),
                  },
                ]}
              />
            )}
          </QueryState>,
        )}
      {show("rules") &&
        panel(
          "告警规则",
          <Button type="primary" onClick={() => openDialog("rule-create")}>
            关联告警规则
          </Button>,
          <>
            <QueryState loading={ruleLinks.isPending} error={ruleLinks.error}>
              {linkRows.length === 0 ? (
                <EmptyNotice
                  title="尚无规则关联"
                  description="登记来源规则身份与明确范围；不在此处伪造来源触发或恢复条件。"
                />
              ) : (
                <DataTable
                  rowKey={(r) => text(r.ruleLinkId)}
                  dataSource={linkRows}
                  pagination={false}
                  columns={[
                    {
                      title: "规则 / 来源",
                      render: (_, r) => (
                        <div>
                          <strong>{text(r.name)}</strong>
                          <div className="v12-event-meta">
                            {text(r.ruleIdentity)}
                          </div>
                        </div>
                      ),
                    },
                    { title: "目标", render: (_, r) => scopeLabel(r) },
                    {
                      title: "匹配方式",
                      render: (_, r) =>
                        r.matchMode === "rule_family"
                          ? "规则族"
                          : "规则 ID（精确）",
                    },
                    {
                      title: "状态",
                      render: (_, r) => <Status value={r.status} />,
                    },
                    {
                      title: "操作",
                      render: (_, r) => (
                        <Space>
                          <Button
                            type="link"
                            onClick={() => openDialog("rule-detail", r)}
                          >
                            详情 / 编辑
                          </Button>
                          <Button
                            type="link"
                            onClick={() => openDialog("rule-toggle", r)}
                          >
                            {r.status === "active" ? "停用" : "启用"}
                          </Button>
                        </Space>
                      ),
                    },
                  ]}
                />
              )}
            </QueryState>
            <p className="v12-notification-note">
              触发与恢复条件由来源告警引擎管理；关联不改变来源告警事实。
            </p>
          </>,
        )}
      {(!embedded || suppressionRows.length > 0) &&
        panel(
          "抑制记录",
          null,
          <QueryState
            loading={suppressions.isPending}
            error={suppressions.error}
          >
            {suppressionRows.length === 0 ? (
              <EmptyNotice
                title="没有抑制记录"
                description="抑制不等于投递回执；窗口结束或关联恢复后，未投递故障按扫描补发。"
              />
            ) : (
              <DataTable
                rowKey={(r) => text(r.suppressionId)}
                dataSource={suppressionRows}
                pagination={false}
                expandable={{ expandedRowRender: (r) => <Details value={r} /> }}
                columns={[
                  {
                    title: "原因",
                    render: (_, r) =>
                      r.silenceId == null ? "停用的规则关联" : "静默窗口",
                  },
                  {
                    title: "依据",
                    render: (_, r) => text(r.ruleLinkId || r.silenceId),
                  },
                  { title: "故障", render: (_, r) => text(r.incidentId) },
                  { title: "路由", render: (_, r) => text(r.routeId) },
                  {
                    title: "判定时间",
                    render: (_, r) => displayTime(r.decidedAt),
                  },
                ]}
              />
            )}
          </QueryState>,
        )}
      {auth.authMode !== "native" && (
        <section className="v12-notification-pad">
          <StepUpControl onReady={setStepExpires} />
        </section>
      )}
      {operationError && <QueryState loading={false} error={operationError} />}
      {dialog?.kind === "channel-create" && (
        <NotificationWrite
          {...proofProps}
          intent={intent(
            "POST",
            "/api/v1/admin/notification-channels",
            channelBody,
          )}
          label="保存通道"
          loading={createChannel.isPending}
          validate={() =>
            !channelName.trim() || !/^https:\/\//.test(channelEndpoint)
              ? "请填写通道名称和 HTTPS 地址。"
              : undefined
          }
          onReady={(options) => createChannel.mutate(options)}
        >
          <Field label="通道名称">
            <Input
              aria-label="通道名称"
              value={channelName}
              onChange={(e) => setChannelName(e.target.value)}
            />
          </Field>
          <Field label="通道端点 https://">
            <Input.Password
              aria-label="通道端点 https://"
              placeholder="https://隔离接收端/hook"
              autoComplete="off"
              visibilityToggle={false}
              value={channelEndpoint}
              onChange={(e) => setChannelEndpoint(e.target.value)}
            />
          </Field>
        </NotificationWrite>
      )}
      {dialog?.kind === "channel-edit" && (
        <NotificationWrite
          {...proofProps}
          intent={intent(
            "PATCH",
            `/api/v1/admin/notification-channels/${text(row.channelId)}`,
            editChannelBody,
          )}
          label="保存通道"
          loading={editChannel.isPending}
          validate={() =>
            channelEndpoint && !/^https:\/\//.test(channelEndpoint)
              ? "请填写有效的 HTTPS 地址。"
              : undefined
          }
          onReady={(options) => editChannel.mutate(options)}
        >
          <Field label="通道名称（只读）">
            <Input
              aria-label="通道名称（只读）"
              readOnly
              value={text(row.name)}
            />
          </Field>
          <Field label="新的通道端点 https://">
            <Input.Password
              aria-label="新的通道端点 https://"
              autoComplete="off"
              visibilityToggle={false}
              value={channelEndpoint}
              onChange={(e) => setChannelEndpoint(e.target.value)}
            />
          </Field>
          <Field label="通道状态">
            <select
              aria-label="通道状态"
              value={channelStatus}
              onChange={(e) =>
                setChannelStatus(e.target.value as "active" | "disabled")
              }
            >
              <option value="active">启用</option>
              <option value="disabled">停用</option>
            </select>
          </Field>
          <Note>现有端点为密封机密，不回显；留空保留原端点。</Note>
        </NotificationWrite>
      )}
      {dialog?.kind === "test" && (
        <NotificationWrite
          {...proofProps}
          intent={intent(
            "POST",
            `/api/v1/admin/notification-channels/${text(row.channelId)}:test`,
            undefined,
          )}
          label="发送受控测试"
          loading={testChannel.isPending}
          onReady={(options) =>
            testChannel.mutate({ channelId: text(row.channelId), options })
          }
        >
          <Field label="通道">
            <Input aria-label="通道" readOnly value={text(row.name)} />
          </Field>
          <Note>
            受控测试会真实发送平台生成的固定测试消息；请使用隔离接收端。超时或中断为未知，不能当作失败或送达。
          </Note>
        </NotificationWrite>
      )}
      {dialog?.kind === "retry" && (
        <NotificationWrite
          {...proofProps}
          intent={intent(
            "POST",
            `/api/v1/admin/notification-deliveries/${text(row.deliveryId)}:retry`,
            undefined,
          )}
          label="重试投递"
          loading={retry.isPending}
          onReady={(options) =>
            retry.mutate({ deliveryId: text(row.deliveryId), options })
          }
        >
          <Note>
            重试会再次真实发送。先核对接收端；旧的未知回执保持未知，可能出现重复接收。
          </Note>
          <Details value={row} />
        </NotificationWrite>
      )}
      {dialog?.kind === "route-create" && (
        <NotificationWrite
          {...proofProps}
          intent={intent(
            "POST",
            "/api/v1/admin/notification-routes",
            routeBody,
          )}
          label="保存路由"
          loading={createRoute.isPending}
          validate={() =>
            !routeService || !routeChannel || !routeSeverity.length
              ? "请选择业务服务、通道和严重度。"
              : undefined
          }
          onReady={(options) => createRoute.mutate(options)}
        >
          <Field label="路由业务服务">
            <select
              aria-label="路由业务服务"
              value={routeService}
              onChange={(e) => setRouteService(e.target.value)}
            >
              <option value="">选择业务服务</option>
              {(services.data ?? []).map((r) => (
                <option key={text(r.serviceId)} value={text(r.serviceId)}>
                  {text(r.name)}
                </option>
              ))}
            </select>
          </Field>
          <Field label="路由通道">
            <select
              aria-label="路由通道"
              value={routeChannel}
              onChange={(e) => setRouteChannel(e.target.value)}
            >
              <option value="">选择通道</option>
              {channelRows.map((r) => (
                <option key={text(r.channelId)} value={text(r.channelId)}>
                  {text(r.name)}
                </option>
              ))}
            </select>
          </Field>
          <Field label="路由严重度">
            <Select
              aria-label="路由严重度"
              mode="multiple"
              value={routeSeverity}
              onChange={setRouteSeverity}
              options={[
                { value: "critical", label: "严重" },
                { value: "warning", label: "警告" },
                { value: "info", label: "提示" },
              ]}
            />
          </Field>
        </NotificationWrite>
      )}
      {dialog?.kind === "silence-create" && (
        <NotificationWrite
          {...proofProps}
          intent={intent("POST", "/api/v1/admin/silences", silenceBody)}
          label="保存静默"
          loading={createSilence.isPending}
          validate={() =>
            !silenceName.trim() ||
            !silenceCluster.trim() ||
            !silenceBody.startsAt ||
            !silenceBody.endsAt ||
            Date.parse(silenceBody.endsAt) <=
              Date.parse(silenceBody.startsAt) ||
            !silenceReason.trim()
              ? "请填写静默名称、集群、有效时间窗和原因。"
              : undefined
          }
          onReady={(options) => createSilence.mutate(options)}
        >
          <Field label="静默名称">
            <Input
              aria-label="静默名称"
              value={silenceName}
              onChange={(e) => setSilenceName(e.target.value)}
            />
          </Field>
          <Field label="静默集群 UID">
            <Input
              aria-label="静默集群 UID"
              value={silenceCluster}
              onChange={(e) => setSilenceCluster(e.target.value)}
            />
          </Field>
          <Field label="静默命名空间（可选）">
            <Input
              aria-label="静默命名空间（可选）"
              value={silenceNamespace}
              onChange={(e) => setSilenceNamespace(e.target.value)}
            />
          </Field>
          <Field label="静默资源标识（可选）">
            <Input
              aria-label="静默资源标识（可选）"
              value={silenceResource}
              onChange={(e) => setSilenceResource(e.target.value)}
            />
          </Field>
          <Field label="开始时间（UTC+08:00）">
            <input
              type="datetime-local"
              step={1}
              aria-label="静默开始时间"
              value={silenceStart}
              onChange={(e) => setSilenceStart(e.target.value)}
            />
          </Field>
          <Field label="结束时间（UTC+08:00）">
            <input
              type="datetime-local"
              step={1}
              aria-label="静默结束时间"
              value={silenceEnd}
              onChange={(e) => setSilenceEnd(e.target.value)}
            />
          </Field>
          <Field label="静默原因">
            <Input.TextArea
              aria-label="静默原因"
              rows={3}
              value={silenceReason}
              onChange={(e) => setSilenceReason(e.target.value)}
            />
          </Field>
        </NotificationWrite>
      )}
      {dialog?.kind === "silence-adjust" && (
        <NotificationWrite
          {...proofProps}
          intent={intent(
            "PATCH",
            `/api/v1/admin/silences/${text(row.silenceId)}`,
            {
              expectedRevision: Number(row.revision),
              endsAt: localInputToInstant(
                adjustEnds[text(row.silenceId)] || "",
              ),
            },
          )}
          label="调整结束时间"
          loading={adjustSilence.isPending}
          validate={() =>
            !localInputToInstant(adjustEnds[text(row.silenceId)] || "")
              ? "请选择有效的结束时间。"
              : undefined
          }
          onReady={(options) =>
            adjustSilence.mutate({
              silenceId: text(row.silenceId),
              revision: Number(row.revision),
              endsAt: localInputToInstant(
                adjustEnds[text(row.silenceId)] || "",
              ),
              options,
            })
          }
        >
          <Field label="结束时间（UTC+08:00）">
            <input
              type="datetime-local"
              step={1}
              value={adjustEnds[text(row.silenceId)] || ""}
              onChange={(e) =>
                setAdjustEnds({
                  ...adjustEnds,
                  [text(row.silenceId)]: e.target.value,
                })
              }
            />
          </Field>
        </NotificationWrite>
      )}
      {dialog?.kind === "silence-end" && (
        <NotificationWrite
          {...proofProps}
          intent={intent(
            "POST",
            `/api/v1/admin/silences/${text(row.silenceId)}:end`,
            { expectedRevision: Number(row.revision) },
          )}
          label="结束静默"
          loading={endSilence.isPending}
          onReady={(options) =>
            endSilence.mutate({
              silenceId: text(row.silenceId),
              revision: Number(row.revision),
              options,
            })
          }
        >
          <Note>仅结束此静默窗口；来源告警状态和已有投递记录保持原样。</Note>
          <Details value={row} />
        </NotificationWrite>
      )}
      {dialog?.kind === "rule-create" && (
        <NotificationWrite
          {...proofProps}
          intent={intent("POST", "/api/v1/admin/alert-rule-links", linkBody)}
          label="保存关联"
          loading={createLink.isPending}
          validate={() =>
            !linkName.trim() || !linkIdentity.trim() || !linkCluster.trim()
              ? "请填写关联名称、规则身份与集群 UID。"
              : undefined
          }
          onReady={(options) => createLink.mutate(options)}
        >
          <Field label="关联名称">
            <Input
              aria-label="关联名称"
              value={linkName}
              onChange={(e) => setLinkName(e.target.value)}
            />
          </Field>
          <Field label="关联匹配方式">
            <select
              aria-label="关联匹配方式"
              value={linkMode}
              onChange={(e) =>
                setLinkMode(e.target.value as "rule_id" | "rule_family")
              }
            >
              <option value="rule_id">规则 ID（精确）</option>
              <option value="rule_family">规则族</option>
            </select>
          </Field>
          <Field label="规则身份">
            <Input
              aria-label="规则身份"
              value={linkIdentity}
              onChange={(e) => setLinkIdentity(e.target.value)}
            />
          </Field>
          <Field label="关联集群 UID">
            <Input
              aria-label="关联集群 UID"
              value={linkCluster}
              onChange={(e) => setLinkCluster(e.target.value)}
            />
          </Field>
          <Field label="关联命名空间（可选）">
            <Input
              aria-label="关联命名空间（可选）"
              value={linkNamespace}
              onChange={(e) => setLinkNamespace(e.target.value)}
            />
          </Field>
          <Field label="关联资源标识（可选）">
            <Input
              aria-label="关联资源标识（可选）"
              value={linkResource}
              onChange={(e) => setLinkResource(e.target.value)}
            />
          </Field>
        </NotificationWrite>
      )}
      {dialog?.kind === "rule-detail" && (
        <V12Modal
          open
          title={title}
          onClose={closeDialog}
          rootClassName="v12-notification-layer"
          footer={<Button onClick={closeDialog}>关闭</Button>}
        >
          <div className="v12-notification-form">
            <dl className="v12-key-values">
              {Object.entries({
                关联名称: text(row.name),
                规则身份: text(row.ruleIdentity),
                匹配方式:
                  row.matchMode === "rule_family"
                    ? "规则族"
                    : "规则 ID（精确）",
                范围: scopeLabel(row),
                修订号: text(row.revision),
                状态: <Status value={row.status} />,
              }).map(([k, v]) => (
                <div key={k}>
                  <dt>{k}</dt>
                  <dd>{v}</dd>
                </div>
              ))}
            </dl>
            <Note>
              规则身份与范围在此版本中不可修改；需要变更时新建关联并停用旧关联。
            </Note>
            <Button onClick={() => openDialog("rule-toggle", row)}>
              调整启停
            </Button>
          </div>
        </V12Modal>
      )}
      {dialog?.kind === "rule-toggle" && (
        <NotificationWrite
          {...proofProps}
          intent={intent(
            "PATCH",
            `/api/v1/admin/alert-rule-links/${text(row.ruleLinkId)}`,
            { expectedRevision: Number(row.revision), status: nextStatus },
          )}
          label={nextStatus === "disabled" ? "停用关联" : "启用关联"}
          loading={toggleLink.isPending}
          onReady={(options) =>
            toggleLink.mutate({
              ruleLinkId: text(row.ruleLinkId),
              revision: Number(row.revision),
              status: nextStatus,
              options,
            })
          }
        >
          <Note>
            仅停止此规则在匹配范围内的新通知，不改变来源告警事实和已有回执。
          </Note>
          <dl className="v12-key-values">
            <div>
              <dt>规则身份</dt>
              <dd>{text(row.ruleIdentity)}</dd>
            </div>
            <div>
              <dt>范围</dt>
              <dd>{scopeLabel(row)}</dd>
            </div>
            <div>
              <dt>修订号</dt>
              <dd>{text(row.revision)}</dd>
            </div>
          </dl>
        </NotificationWrite>
      )}
    </div>
  );
}
