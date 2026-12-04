// UI mechanism fixture; no database, browser visual or live authorization claim.
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  render,
  screen,
  within,
  waitFor,
  fireEvent,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { NotificationsPage } from "../src/pages/admin/NotificationsPage";
import {
  getNotificationChannels,
  getNotificationRoutes,
  getNotificationDeliveries,
  getNotificationSilences,
  getNotificationRuleLinks,
  getNotificationSuppressions,
  getBusinessServices,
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
} from "../src/api/generated/platform";
import { setNativeCredentials } from "../src/api/client";

vi.mock("../src/app/ClusterContext", () => ({
  useOperationalCluster: () => ({ clusterUid: "cluster-a" }),
}));

vi.mock("../src/auth/AuthProvider", () => ({
  useAuth: () => ({
    authMode: "native",
    nativeSession: {
      sessionRef: "session:fixture",
      revocation: { sessionVersion: 1 },
      csrf: { token: "fixture-csrf-key-0001" },
    },
  }),
}));
vi.mock("../src/auth/NativeStepUpControl", () => ({
  NativeStepUpControl: ({
    onReady,
  }: {
    onReady: (expires: string, id: string) => void;
  }) => (
    <button onClick={() => onReady("2099-01-01T00:00:00Z", "fixture-proof")}>
      fixture verification
    </button>
  ),
}));
vi.mock("../src/api/generated/platform", async (original) => ({
  ...(await original<object>()),
  getNotificationChannels: vi.fn(),
  getNotificationRoutes: vi.fn(),
  getNotificationDeliveries: vi.fn(),
  getNotificationSilences: vi.fn(),
  getNotificationRuleLinks: vi.fn(),
  getNotificationSuppressions: vi.fn(),
  getBusinessServices: vi.fn(),
  createNotificationChannel: vi.fn(),
  updateNotificationChannel: vi.fn(),
  createNotificationRoute: vi.fn(),
  createNotificationSilence: vi.fn(),
  updateNotificationSilence: vi.fn(),
  endNotificationSilence: vi.fn(),
  createNotificationRuleLink: vi.fn(),
  updateNotificationRuleLink: vi.fn(),
  testNotificationChannel: vi.fn(),
  retryNotificationDelivery: vi.fn(),
}));

const envelope = (data: unknown[]) => ({
  status: 200,
  headers: new Headers(),
  data: { data, meta: { nextCursor: null }, requestId: "unit" },
});

beforeEach(() => {
  vi.clearAllMocks();
  for (const method of [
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
  ])
    vi.mocked(method).mockResolvedValue(envelope([]) as never);
  setNativeCredentials("fixture-tenant", "fixture-csrf-key-0001");
  vi.mocked(getNotificationChannels).mockResolvedValue(
    envelope([
      {
        channelId: "ch-1",
        name: "隔离接收端",
        kind: "webhook",
        endpointDigest: "sha256:abcd",
        status: "active",
        revision: 1,
      },
    ]) as never,
  );
  vi.mocked(getNotificationRoutes).mockResolvedValue(
    envelope([
      {
        routeId: "rt-1",
        serviceId: "sv-1",
        channelId: "ch-1",
        severity: ["warning"],
        status: "active",
        revision: 1,
      },
    ]) as never,
  );
  vi.mocked(getNotificationDeliveries).mockResolvedValue(
    envelope([
      {
        deliveryId: "dl-1",
        channelId: "ch-1",
        kind: "incident_open",
        state: "unknown",
        attempt: 1,
        responseSummary: "timeout: outcome not confirmed by receiver",
        dispatchedAt: "2026-12-01T01:00:00Z",
      },
      {
        deliveryId: "dl-2",
        channelId: "ch-1",
        kind: "controlled_test",
        state: "delivered",
        attempt: 1,
        responseSummary: "http 200",
        dispatchedAt: "2026-12-01T01:00:00Z",
      },
    ]) as never,
  );
  vi.mocked(getBusinessServices).mockResolvedValue(
    envelope([{ serviceId: "svc-1", name: "交易服务" }]) as never,
  );
  vi.mocked(getNotificationSilences).mockResolvedValue(
    envelope([
      {
        silenceId: "sl-active",
        name: "维护窗口",
        clusterUid: "cluster-a",
        namespace: "apps",
        startsAt: "2020-01-01T00:00:00Z",
        endsAt: "2090-01-01T00:00:00Z",
        reason: "计划内维护",
        status: "active",
        revision: 1,
      },
      {
        silenceId: "sl-pending",
        name: "未来窗口",
        clusterUid: "cluster-a",
        namespace: "",
        startsAt: "2090-01-01T00:00:00Z",
        endsAt: "2091-01-01T00:00:00Z",
        reason: "待开始",
        status: "active",
        revision: 1,
      },
      {
        silenceId: "sl-expired",
        name: "过期窗口",
        clusterUid: "cluster-a",
        namespace: "",
        startsAt: "2019-01-01T00:00:00Z",
        endsAt: "2020-06-01T00:00:00Z",
        reason: "已到期",
        status: "active",
        revision: 1,
      },
      {
        silenceId: "sl-ended",
        name: "已结束窗口",
        clusterUid: "cluster-a",
        namespace: "",
        startsAt: "2019-01-01T00:00:00Z",
        endsAt: "2019-06-01T00:00:00Z",
        reason: "手动结束",
        status: "ended",
        endedAt: "2019-05-01T00:00:00Z",
        revision: 2,
      },
    ]) as never,
  );
  vi.mocked(getNotificationRuleLinks).mockResolvedValue(
    envelope([
      {
        ruleLinkId: "rl-1",
        name: "噪音规则",
        matchMode: "rule_id",
        ruleIdentity: "KubePodCrashLooping",
        clusterUid: "cluster-a",
        namespace: "",
        status: "active",
        revision: 1,
      },
    ]) as never,
  );
  vi.mocked(getNotificationSuppressions).mockResolvedValue(
    envelope([
      {
        suppressionId: "sup-1",
        silenceId: "sl-active",
        ruleLinkId: null,
        incidentId: "inc-1",
        routeId: "rt-1",
        decidedAt: "2026-12-01T01:00:00Z",
      },
      {
        suppressionId: "sup-2",
        silenceId: null,
        ruleLinkId: "rl-1",
        incidentId: "inc-2",
        routeId: "rt-1",
        decidedAt: "2026-12-01T01:05:00Z",
      },
    ]) as never,
  );
});

function renderPage() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <NotificationsPage />
    </QueryClientProvider>,
  );
}

describe("notifications admin page", () => {
  it("lists channels with endpoint digests only", async () => {
    renderPage();
    expect(await screen.findByText("隔离接收端")).toBeTruthy();
    expect(screen.getByText("sha256:abcd")).toBeTruthy();
  });
  it("keeps unknown delivery outcomes honest", async () => {
    renderPage();
    expect(
      await screen.findAllByText("结果未知（未确认为送达或失败）"),
    ).toBeTruthy();
    expect(await screen.findByText(/outcome not confirmed/)).toBeTruthy();
    expect(screen.getAllByText("已确认送达").length).toBeGreaterThan(0);
  });
  it("labels controlled tests separately from incident dispatches", async () => {
    renderPage();
    expect((await screen.findAllByText("受控测试")).length).toBeGreaterThan(0);
    expect(screen.getByText("故障开启")).toBeTruthy();
  });
  it("derives silence window states from absolute instants", async () => {
    renderPage();
    await screen.findByText("维护窗口");
    await waitFor(() =>
      expect(screen.getAllByText("生效中").length).toBeGreaterThan(0),
    );
    expect(screen.getAllByText("未开始").length).toBeGreaterThan(0);
    expect(screen.getAllByText("已到期").length).toBeGreaterThan(0);
    expect(screen.getAllByText("已结束").length).toBeGreaterThan(0);
    expect(
      screen.getAllByText("cluster-a · 全部命名空间 · 全部资源").length,
    ).toBeGreaterThan(0);
    expect(
      screen.getAllByText("cluster-a · apps · 全部资源").length,
    ).toBeGreaterThan(0);
  });
  it("explains why notifications were suppressed", async () => {
    renderPage();
    await screen.findByText("抑制记录");
    await waitFor(() =>
      expect(screen.getAllByText("停用的规则关联").length).toBeGreaterThan(0),
    );
    // One row traces a silence, the other a disabled rule link.
    expect(screen.getAllByText("静默窗口").length).toBeGreaterThan(0);
    expect(screen.getAllByText("inc-1").length).toBeGreaterThan(0);
    expect(screen.getAllByText("inc-2").length).toBeGreaterThan(0);
  });
  it("ends an active silence with its exact revision", async () => {
    renderPage();
    await screen.findByText("维护窗口");
    fireEvent.click(screen.getAllByRole("button", { name: "结束静默" })[0]);
    const button = await verifiedDialogButton("结束静默");
    await waitFor(() => expect(button).not.toBeDisabled());
    fireEvent.click(button);
    await waitFor(() => expect(endNotificationSilence).toHaveBeenCalledOnce());
    const [silenceId, body, options] = vi.mocked(endNotificationSilence).mock
      .calls[0];
    expect(silenceId).toBe("sl-active");
    expect(body).toEqual({ expectedRevision: 1 });
    const headers = (options as RequestInit).headers as Record<string, string>;
    expect(headers["X-Ops-Step-Up-Challenge"]).toBe("fixture-proof");
    expect(headers["X-CSRF-Token"]).toBe("fixture-csrf-key-0001");
    expect(headers["Idempotency-Key"]).toBeTruthy();
  });
  it("submits silence windows as absolute instants from UTC+08:00 input", async () => {
    renderPage();
    await screen.findByText("维护窗口");
    fireEvent.click(screen.getByRole("button", { name: "新建静默窗口" }));
    fireEvent.change(screen.getByLabelText("静默名称"), {
      target: { value: "演练窗口" },
    });
    fireEvent.change(screen.getByLabelText("静默集群 UID"), {
      target: { value: "cluster-a" },
    });
    fireEvent.change(screen.getByLabelText("静默开始时间"), {
      target: { value: "2026-12-03T09:00:00" },
    });
    fireEvent.change(screen.getByLabelText("静默结束时间"), {
      target: { value: "2026-12-03T11:00:00" },
    });
    fireEvent.change(screen.getByLabelText("静默原因"), {
      target: { value: "计划内维护" },
    });
    const button = await verifiedDialogButton("保存静默");
    await waitFor(() => expect(button).not.toBeDisabled());
    fireEvent.click(button);
    await waitFor(() =>
      expect(createNotificationSilence).toHaveBeenCalledOnce(),
    );
    const [body] = vi.mocked(createNotificationSilence).mock.calls[0];
    expect(body.startsAt).toBe("2026-12-03T01:00:00.000Z");
    expect(body.endsAt).toBe("2026-12-03T03:00:00.000Z");
    expect(body.name).toBe("演练窗口");
  });
  it("disables an active rule link through the contract patch", async () => {
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "停用" }));
    const button = await verifiedDialogButton("停用关联");
    await waitFor(() => expect(button).not.toBeDisabled());
    fireEvent.click(button);
    await waitFor(() =>
      expect(updateNotificationRuleLink).toHaveBeenCalledOnce(),
    );
    const [ruleLinkId, body] = vi.mocked(updateNotificationRuleLink).mock
      .calls[0];
    expect(ruleLinkId).toBe("rl-1");
    expect(body).toEqual({ expectedRevision: 1, status: "disabled" });
  });
});

async function verifiedDialogButton(label: string) {
  await screen.findByText("fixture verification");
  const modal = document.querySelector(".ant-modal") as HTMLElement;
  fireEvent.click(within(modal).getByText("fixture verification"));
  return await within(modal).findByRole("button", { name: label });
}
it.each([
  ["保存通道", "添加通道", createNotificationChannel, 1],
  ["保存路由", "新建路由", createNotificationRoute, 1],
  ["发送受控测试", "测试投递", testNotificationChannel, 1],
  ["重试投递", "重试投递", retryNotificationDelivery, 1],
] as const)(
  "%s forwards the verified request headers",
  async (label, open, method, optionsIndex) => {
    renderPage();
    await screen.findByText("隔离接收端");
    fireEvent.click(screen.getAllByRole("button", { name: open })[0]);
    if (label === "保存通道") {
      fireEvent.change(screen.getByLabelText("通道名称"), {
        target: { value: "新通道" },
      });
      fireEvent.change(screen.getByLabelText("通道端点 https://"), {
        target: { value: "https://receiver.example.test/hook" },
      });
    }
    if (label === "保存路由") {
      await screen.findByRole("option", { name: "交易服务" });
      fireEvent.change(screen.getByLabelText("路由业务服务"), {
        target: { value: "svc-1" },
      });
      fireEvent.change(screen.getByLabelText("路由通道"), {
        target: { value: "ch-1" },
      });
    }
    const button = await verifiedDialogButton(label);
    await waitFor(() => expect(button).not.toBeDisabled());
    fireEvent.click(button);
    await waitFor(() => expect(method).toHaveBeenCalledOnce());
    const options = vi.mocked(method).mock.calls[0][
        optionsIndex
      ] as RequestInit,
      headers = options.headers as Record<string, string>;
    expect(headers["X-Ops-Step-Up-Challenge"]).toBe("fixture-proof");
    expect(headers["X-CSRF-Token"]).toBe("fixture-csrf-key-0001");
    expect(headers["Idempotency-Key"]).toBeTruthy();
  },
);
it("shows local input errors without requesting or sending a write", async () => {
  renderPage();
  await screen.findByText("隔离接收端");
  fireEvent.click(screen.getByRole("button", { name: "添加通道" }));
  fireEvent.click(await screen.findByRole("button", { name: "保存通道" }));
  expect(await screen.findByText("请填写通道名称和 HTTPS 地址。")).toBeTruthy();
  expect(createNotificationChannel).not.toHaveBeenCalled();
  fireEvent.change(screen.getByLabelText("通道名称"), {
    target: { value: "新通道" },
  });
  fireEvent.change(screen.getByLabelText("通道端点 https://"), {
    target: { value: "https://receiver.example.test/hook" },
  });
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "保存通道" })).toBeDisabled(),
  );
});
it("edits sealed endpoint material with a fresh revision without echoing it", async () => {
  renderPage();
  await screen.findByText("隔离接收端");
  fireEvent.click(screen.getByRole("button", { name: "编辑" }));
  const endpoint = await screen.findByLabelText("新的通道端点 https://");
  expect(endpoint).toHaveValue("");
  fireEvent.change(endpoint, {
    target: { value: "https://receiver.example.test/new-hook" },
  });
  const button = await verifiedDialogButton("保存通道");
  await waitFor(() => expect(button).not.toBeDisabled());
  fireEvent.click(button);
  await waitFor(() => expect(updateNotificationChannel).toHaveBeenCalledOnce());
  expect(vi.mocked(updateNotificationChannel).mock.calls[0][1]).toEqual({
    expectedRevision: 1,
    status: "active",
    endpoint: "https://receiver.example.test/new-hook",
  });
});
