import { useQuery, useMutation } from "@tanstack/react-query";
import { useEffect, useState } from "react";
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
import { DataTable, Surface } from "../../components/v12/primitives";
import { record, text, displayTime } from "../../components/data";
import { useOperationalCluster } from "../../app/ClusterContext";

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
  return state === "生效中" ? "healthy" : state === "未知" ? "unknown" : "default";
}

// The page edits windows in UTC+08:00 like the event pages and submits
// absolute instants; the server stores and evaluates timestamptz.
function localInputToInstant(raw: string): string {
  return raw ? new Date(raw + "+08:00").toISOString() : "";
}

// Each write re-verifies the exact body through the native step-up bound to
// the notification administration operation.
function StepUpAction({
  intent,
  oidcReady,
  label,
  loading,
  onReady,
}: {
  intent: NativeWriteIntent;
  oidcReady: boolean;
  label: string;
  loading: boolean;
  onReady: (options: RequestInit) => void;
}) {
  const proof = useNativeWriteProof(intent, oidcReady);
  return (
    <Space wrap className="status-note">
      {proof.verification}
      <Button
        disabled={!proof.ready}
        loading={loading}
        onClick={() => void onReady(proof.options())}
      >
        {label}
      </Button>
    </Space>
  );
}

export function NotificationsPage() {
  const auth = useAuth();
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
      setRouteService("");
      setRouteChannel("");
      void routes.refetch();
    },
  });
  const testChannel = useMutation({
    mutationFn: (input: { channelId: string; options?: RequestInit }) =>
      checked(testNotificationChannel(input.channelId, input.options)),
    onSuccess: () => void deliveries.refetch(),
  });
  const retry = useMutation({
    mutationFn: (input: { deliveryId: string; options?: RequestInit }) =>
      checked(retryNotificationDelivery(input.deliveryId, input.options)),
    onSuccess: () => void deliveries.refetch(),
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
    onSuccess: () => void silences.refetch(),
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
    onSuccess: () => void silences.refetch(),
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
    onSuccess: () => void ruleLinks.refetch(),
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

  return (
    <>
      <PageHeading
        title="通知路由与投递"
        description="通道端点是密封保存的机密，只回显摘要。回执如实区分送达、失败与未知；未知不代表失败，需重试确认。"
      />
      {errors.length > 0 && (
        <QueryState
          loading={false}
          error={errors[0]}
          retry={() => void deliveries.refetch()}
        />
      )}
      <section className="section">
        <h3>通知通道</h3>
        <p className="muted">
          受控测试会真实发送一条测试通知；验证必须使用隔离接收端，不得指向真实人员。
        </p>
        <QueryState loading={channels.isPending} error={channels.error}>
          <DataTable
            rowKey={(row) => text(row.channelId)}
            dataSource={channelRows}
            pagination={false}
            columns={[
              { title: "名称", render: (_, row) => text(row.name) },
              { title: "类型", render: (_, row) => text(row.kind) },
              {
                title: "端点摘要",
                render: (_, row) => text(row.endpointDigest),
              },
              {
                title: "状态",
                render: (_, row) => (
                  <Status value={text(row.status) || "unknown"} />
                ),
              },
              {
                title: "受控测试",
                render: (_, row) => {
                  const channel = row;
                  const body = undefined;
                  return (
                    <StepUpAction
                      intent={administrativeWrite(
                        "notification_administration",
                        "POST",
                        `/api/v1/admin/notification-channels/${text(channel.channelId)}:test`,
                        body,
                      )}
                      oidcReady={oidcReady}
                      label="发送受控测试"
                      loading={testChannel.isPending}
                      onReady={(options) =>
                        testChannel.mutate({
                          channelId: text(channel.channelId),
                          options,
                        })
                      }
                    />
                  );
                },
              },
            ]}
          />
        </QueryState>
        <div className="action-grid">
          <Input
            aria-label="通道名称"
            placeholder="通道名称"
            value={channelName}
            onChange={(e) => setChannelName(e.target.value)}
          />
          <Input
            aria-label="通道端点 https://"
            placeholder="https://隔离接收端/hook"
            value={channelEndpoint}
            onChange={(e) => setChannelEndpoint(e.target.value)}
          />
        </div>
        <StepUpAction
          intent={administrativeWrite(
            "notification_administration",
            "POST",
            "/api/v1/admin/notification-channels",
            channelBody,
          )}
          oidcReady={oidcReady}
          label="登记通道"
          loading={createChannel.isPending}
          onReady={(options) => void createChannel.mutate(options)}
        />
      </section>
      <section className="section">
        <h3>业务服务路由</h3>
        <p className="muted">
          派发时按当时的业务归属与权限解析路由；停用服务或来源不会代发。
        </p>
        <QueryState loading={routes.isPending} error={routes.error}>
          <DataTable
            rowKey={(row) => text(row.routeId)}
            dataSource={routeRows}
            pagination={false}
            expandable={{
              expandedRowRender: (row) => <Details value={row} />,
            }}
            columns={[
              {
                title: "业务服务",
                render: (_, row) => text(row.serviceId),
              },
              {
                title: "通道",
                render: (_, row) => text(row.channelId),
              },
              {
                title: "严重度",
                render: (_, row) =>
                  ((row.severity as string[]) ?? []).join("、"),
              },
              {
                title: "状态",
                render: (_, row) => (
                  <Status value={text(row.status) || "unknown"} />
                ),
              },
            ]}
          />
        </QueryState>
        <Space wrap className="status-note">
          <Select
            aria-label="路由业务服务"
            placeholder="选择业务服务"
            style={{ minWidth: 220 }}
            value={routeService || undefined}
            onChange={setRouteService}
            options={(services.data ?? []).map((service) => ({
              value: text(service.serviceId),
              label: text(service.name),
            }))}
          />
          <Select
            aria-label="路由通道"
            placeholder="选择通道"
            style={{ minWidth: 180 }}
            value={routeChannel || undefined}
            onChange={setRouteChannel}
            options={channelRows.map((row) => ({
              value: text(row.channelId),
              label: text(row.name),
            }))}
          />
          <Select
            aria-label="路由严重度"
            mode="multiple"
            style={{ minWidth: 200 }}
            value={routeSeverity}
            onChange={setRouteSeverity}
            options={[
              { value: "critical", label: "critical" },
              { value: "warning", label: "warning" },
              { value: "info", label: "info" },
            ]}
          />
        </Space>
        <StepUpAction
          intent={administrativeWrite(
            "notification_administration",
            "POST",
            "/api/v1/admin/notification-routes",
            routeBody,
          )}
          oidcReady={oidcReady}
          label="登记路由"
          loading={createRoute.isPending}
          onReady={(options) => void createRoute.mutate(options)}
        />
      </section>
      <section className="section">
        <h3>静默窗口</h3>
        <p className="muted">
          静默只推迟通知发送：告警、故障与证据保持原样。窗口按绝对时间生效与到期，到期自动失效；窗口结束后，尚未投递的故障会按扫描补发，每次抑制都留有可查记录。
        </p>
        <QueryState
          loading={silences.isPending}
          error={silences.error}
          retry={() => void silences.refetch()}
          empty={silences.isSuccess && silenceRows.length === 0}
        >
          <DataTable
            rowKey={(row) => text(row.silenceId)}
            dataSource={silenceRows}
            pagination={false}
            scroll={{ x: 1100 }}
            columns={[
              { title: "名称", render: (_, row) => text(row.name) },
              {
                title: "范围",
                render: (_, row) =>
                  [
                    text(row.clusterUid),
                    row.namespace ? text(row.namespace) : "全部命名空间",
                    row.resourceCanonicalId
                      ? text(row.resourceCanonicalId)
                      : "全部资源",
                  ].join(" · "),
              },
              {
                title: "开始（UTC+08:00）",
                render: (_, row) => displayTime(row.startsAt),
              },
              {
                title: "结束（UTC+08:00）",
                render: (_, row) => displayTime(row.endsAt),
              },
              {
                title: "状态",
                render: (_, row) => {
                  const state = silenceState(row, now);
                  return (
                    <>
                      <Status value={silenceStateValue(state)} />
                      <span> {state}</span>
                    </>
                  );
                },
              },
              {
                title: "原因",
                render: (_, row) => text(row.reason),
              },
              {
                title: "操作",
                render: (_, row) => {
                  if (text(row.status) !== "active") {
                    return <span className="muted">已结束</span>;
                  }
                  const silenceId = text(row.silenceId);
                  const revision = Number(row.revision);
                  const nextEnd = localInputToInstant(
                    adjustEnds[silenceId] ?? "",
                  );
                  return (
                    <Space wrap className="status-note">
                      <Input
                        aria-label={"调整结束时间-" + silenceId}
                        type="datetime-local"
                        step="1"
                        style={{ width: 190 }}
                        value={adjustEnds[silenceId] ?? ""}
                        onChange={(e) =>
                          setAdjustEnds((prev) => ({
                            ...prev,
                            [silenceId]: e.target.value,
                          }))
                        }
                      />
                      <StepUpAction
                        intent={administrativeWrite(
                          "notification_administration",
                          "PATCH",
                          `/api/v1/admin/silences/${silenceId}`,
                          { expectedRevision: revision, endsAt: nextEnd },
                        )}
                        oidcReady={oidcReady}
                        label="调整结束时间"
                        loading={adjustSilence.isPending}
                        onReady={(options) =>
                          adjustSilence.mutate({
                            silenceId,
                            revision,
                            endsAt: nextEnd,
                            options,
                          })
                        }
                      />
                      <StepUpAction
                        intent={administrativeWrite(
                          "notification_administration",
                          "POST",
                          `/api/v1/admin/silences/${silenceId}:end`,
                          { expectedRevision: revision },
                        )}
                        oidcReady={oidcReady}
                        label="结束静默"
                        loading={endSilence.isPending}
                        onReady={(options) =>
                          endSilence.mutate({ silenceId, revision, options })
                        }
                      />
                    </Space>
                  );
                },
              },
            ]}
          />
        </QueryState>
        <div className="action-grid">
          <Input
            aria-label="静默名称"
            placeholder="静默名称"
            value={silenceName}
            onChange={(e) => setSilenceName(e.target.value)}
          />
          <Input
            aria-label="静默集群 UID"
            placeholder="集群 UID（已注册）"
            value={silenceCluster}
            onChange={(e) => setSilenceCluster(e.target.value)}
          />
          <Input
            aria-label="静默命名空间（可选）"
            placeholder="命名空间（可选，留空为整个集群）"
            value={silenceNamespace}
            onChange={(e) => setSilenceNamespace(e.target.value)}
          />
          <Input
            aria-label="静默资源标识（可选）"
            placeholder="规范资源标识（可选）"
            value={silenceResource}
            onChange={(e) => setSilenceResource(e.target.value)}
          />
          <Input
            aria-label="静默开始时间"
            type="datetime-local"
            step="1"
            title="开始时间（UTC+08:00）"
            value={silenceStart}
            onChange={(e) => setSilenceStart(e.target.value)}
          />
          <Input
            aria-label="静默结束时间"
            type="datetime-local"
            step="1"
            title="结束时间（UTC+08:00）"
            value={silenceEnd}
            onChange={(e) => setSilenceEnd(e.target.value)}
          />
          <Input
            aria-label="静默原因"
            placeholder="原因"
            value={silenceReason}
            onChange={(e) => setSilenceReason(e.target.value)}
          />
        </div>
        <StepUpAction
          intent={administrativeWrite(
            "notification_administration",
            "POST",
            "/api/v1/admin/silences",
            silenceBody,
          )}
          oidcReady={oidcReady}
          label="登记静默窗口"
          loading={createSilence.isPending}
          onReady={(options) => void createSilence.mutate(options)}
        />
      </section>
      <section className="section">
        <h3>告警规则关联</h3>
        <p className="muted">
          关联把来源告警规则身份登记到指定范围，便于追溯；创建或启用关联不改变任何通知行为，停用关联后该规则在范围内的新故障不再触发通知，恢复启用即继续。
        </p>
        <QueryState
          loading={ruleLinks.isPending}
          error={ruleLinks.error}
          retry={() => void ruleLinks.refetch()}
          empty={ruleLinks.isSuccess && linkRows.length === 0}
        >
          <DataTable
            rowKey={(row) => text(row.ruleLinkId)}
            dataSource={linkRows}
            pagination={false}
            columns={[
              { title: "名称", render: (_, row) => text(row.name) },
              {
                title: "匹配方式",
                render: (_, row) =>
                  text(row.matchMode) === "rule_family" ? "规则族" : "规则 ID",
              },
              {
                title: "规则身份",
                render: (_, row) => text(row.ruleIdentity),
              },
              {
                title: "范围",
                render: (_, row) =>
                  [
                    text(row.clusterUid),
                    row.namespace ? text(row.namespace) : "全部命名空间",
                    row.resourceCanonicalId
                      ? text(row.resourceCanonicalId)
                      : "全部资源",
                  ].join(" · "),
              },
              {
                title: "状态",
                render: (_, row) => <Status value={text(row.status)} />,
              },
              {
                title: "启停",
                render: (_, row) => {
                  const link = row;
                  const next = text(link.status) === "active" ? "disabled" : "active";
                  return (
                    <StepUpAction
                      intent={administrativeWrite(
                        "notification_administration",
                        "PATCH",
                        `/api/v1/admin/alert-rule-links/${text(link.ruleLinkId)}`,
                        {
                          expectedRevision: Number(link.revision),
                          status: next,
                        },
                      )}
                      oidcReady={oidcReady}
                      label={next === "disabled" ? "停用关联" : "启用关联"}
                      loading={toggleLink.isPending}
                      onReady={(options) =>
                        toggleLink.mutate({
                          ruleLinkId: text(link.ruleLinkId),
                          revision: Number(link.revision),
                          status: next as "active" | "disabled",
                          options,
                        })
                      }
                    />
                  );
                },
              },
            ]}
          />
        </QueryState>
        <div className="action-grid">
          <Input
            aria-label="关联名称"
            placeholder="关联名称"
            value={linkName}
            onChange={(e) => setLinkName(e.target.value)}
          />
          <Select
            aria-label="关联匹配方式"
            style={{ minWidth: 140 }}
            value={linkMode}
            onChange={setLinkMode}
            options={[
              { value: "rule_id", label: "规则 ID（精确）" },
              { value: "rule_family", label: "规则族" },
            ]}
          />
          <Input
            aria-label="规则身份"
            placeholder="来源规则身份（如 KubePodCrashLooping）"
            value={linkIdentity}
            onChange={(e) => setLinkIdentity(e.target.value)}
          />
          <Input
            aria-label="关联集群 UID"
            placeholder="集群 UID（已注册）"
            value={linkCluster}
            onChange={(e) => setLinkCluster(e.target.value)}
          />
          <Input
            aria-label="关联命名空间（可选）"
            placeholder="命名空间（可选，留空为整个集群）"
            value={linkNamespace}
            onChange={(e) => setLinkNamespace(e.target.value)}
          />
          <Input
            aria-label="关联资源标识（可选）"
            placeholder="规范资源标识（可选）"
            value={linkResource}
            onChange={(e) => setLinkResource(e.target.value)}
          />
        </div>
        <StepUpAction
          intent={administrativeWrite(
            "notification_administration",
            "POST",
            "/api/v1/admin/alert-rule-links",
            linkBody,
          )}
          oidcReady={oidcReady}
          label="登记规则关联"
          loading={createLink.isPending}
          onReady={(options) => void createLink.mutate(options)}
        />
      </section>
      <section className="section">
        <h3>投递回执</h3>
        <p className="muted">
          回执按尝试次数记录；重试会再次真实发送，未知结果在确认前保持未知。
        </p>
        <QueryState
          loading={deliveries.isPending}
          error={deliveries.error}
          retry={() => void deliveries.refetch()}
          empty={deliveries.isSuccess && deliveryRows.length === 0}
        >
          <DataTable
            rowKey={(row) => text(row.deliveryId)}
            dataSource={deliveryRows}
            pagination={false}
            scroll={{ x: 900 }}
            expandable={{
              expandedRowRender: (row) => <Details value={row} />,
            }}
            columns={[
              {
                title: "类型",
                render: (_, row) =>
                  text(row.kind) === "controlled_test"
                    ? "受控测试"
                    : "故障开启",
              },
              {
                title: "结果",
                render: (_, row) => (
                  <Status
                    value={
                      text(row.state) === "delivered"
                        ? "healthy"
                        : text(row.state) === "unknown"
                          ? "unknown"
                          : "unhealthy"
                    }
                  />
                ),
              },
              {
                title: "结果说明",
                render: (_, row) =>
                  stateLabels[text(row.state)] ?? "未读取回执",
              },
              { title: "尝试", render: (_, row) => text(row.attempt) },
              {
                title: "响应摘要",
                render: (_, row) => text(row.responseSummary),
              },
              {
                title: "派发时间",
                render: (_, row) => displayTime(row.dispatchedAt),
              },
              {
                title: "重试",
                render: (_, row) => {
                  const delivery = row;
                  return (
                    <StepUpAction
                      intent={administrativeWrite(
                        "notification_administration",
                        "POST",
                        `/api/v1/admin/notification-deliveries/${text(delivery.deliveryId)}:retry`,
                        undefined,
                      )}
                      oidcReady={oidcReady}
                      label="重试投递"
                      loading={retry.isPending}
                      onReady={(options) =>
                        retry.mutate({
                          deliveryId: text(delivery.deliveryId),
                          options,
                        })
                      }
                    />
                  );
                },
              },
            ]}
          />
        </QueryState>
      </section>
      <section className="section">
        <h3>抑制记录</h3>
        <p className="muted">
          这里回答“某条通知为什么没有发出”：每行记录首个决定抑制该（故障，路由）通知的静默或停用关联。抑制不是回执，窗口结束或关联恢复后，未投递的故障会按扫描补发。
        </p>
        <QueryState
          loading={suppressions.isPending}
          error={suppressions.error}
          retry={() => void suppressions.refetch()}
          empty={suppressions.isSuccess && suppressionRows.length === 0}
        >
          <DataTable
            rowKey={(row) => text(row.suppressionId)}
            dataSource={suppressionRows}
            pagination={false}
            expandable={{
              expandedRowRender: (row) => <Details value={row} />,
            }}
            columns={[
              {
                title: "抑制来源",
                render: (_, row) =>
                  row.silenceId == null ? "停用的规则关联" : "静默窗口",
              },
              {
                title: "规则标识",
                render: (_, row) =>
                  row.silenceId == null
                    ? text(row.ruleLinkId)
                    : text(row.silenceId),
              },
              { title: "故障", render: (_, row) => text(row.incidentId) },
              { title: "路由", render: (_, row) => text(row.routeId) },
              {
                title: "判定时间",
                render: (_, row) => displayTime(row.decidedAt),
              },
            ]}
          />
        </QueryState>
      </section>
      {auth.authMode !== "native" && (
        <section className="section">
          <StepUpControl onReady={setStepExpires} />
        </section>
      )}
      {(createChannel.error ??
        createRoute.error ??
        testChannel.error ??
        retry.error ??
        createSilence.error ??
        adjustSilence.error ??
        endSilence.error ??
        createLink.error ??
        toggleLink.error) && (
        <section className="section">
          <Alert
            type="error"
            title="通知操作失败"
            description="核对通道、路由与接收端配置后重试；未知结果需以重试确认，不自动视为成功。"
          />
        </section>
      )}
    </>
  );
}
