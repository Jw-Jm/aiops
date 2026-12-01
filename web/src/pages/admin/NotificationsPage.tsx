import { useQuery, useMutation } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Alert, Button, Input, Select, Space } from "antd";
import {
  getBusinessServices,
  getNotificationChannels,
  getNotificationDeliveries,
  getNotificationRoutes,
  createNotificationChannel,
  createNotificationRoute,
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
  const channelRows = ((channels.data?.data ?? []) as unknown[]).map(record);
  const routeRows = ((routes.data?.data ?? []) as unknown[]).map(record);
  const deliveryRows = ((deliveries.data?.data ?? []) as unknown[]).map(record);
  const errors = [channels.error, routes.error, deliveries.error].filter(
    Boolean,
  );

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
      {auth.authMode !== "native" && (
        <section className="section">
          <StepUpControl onReady={setStepExpires} />
        </section>
      )}
      {(createChannel.error ??
        createRoute.error ??
        testChannel.error ??
        retry.error) && (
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
