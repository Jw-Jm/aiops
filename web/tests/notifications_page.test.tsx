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
  getBusinessServices,
  createNotificationChannel,
  createNotificationRoute,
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
  getBusinessServices: vi.fn(),
  createNotificationChannel: vi.fn(),
  createNotificationRoute: vi.fn(),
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
    createNotificationRoute,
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
  vi.mocked(getBusinessServices).mockResolvedValue(envelope([]) as never);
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
    expect((await screen.findAllByText("受控测试")).length).toBeGreaterThan(1);
    expect(screen.getByText("故障开启")).toBeTruthy();
  });
});

it.each([
  ["登记通道", createNotificationChannel, 1],
  ["登记路由", createNotificationRoute, 1],
  ["发送受控测试", testNotificationChannel, 1],
  ["重试投递", retryNotificationDelivery, 1],
] as const)(
  "%s forwards the verified request headers",
  async (label, method, optionsIndex) => {
    renderPage();
    await screen.findByText("隔离接收端");
    const button = screen.getAllByRole("button", { name: label })[0];
    const group = button.closest(".ant-space")!;
    fireEvent.click(
      within(group as HTMLElement).getByText("fixture verification"),
    );
    await waitFor(() => expect(button).not.toBeDisabled());
    fireEvent.click(button);
    await waitFor(() => expect(method).toHaveBeenCalledOnce());
    const options = vi.mocked(method).mock.calls[0][
      optionsIndex
    ] as RequestInit;
    const headers = options.headers as Record<string, string>;
    expect(headers["X-Ops-Step-Up-Challenge"]).toBe("fixture-proof");
    expect(headers["X-CSRF-Token"]).toBe("fixture-csrf-key-0001");
    expect(headers["Idempotency-Key"]).toBeTruthy();
  },
);
