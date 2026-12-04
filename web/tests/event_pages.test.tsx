import { beforeEach, expect, it, vi } from "vitest";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ConfigProvider } from "antd";
import { FindingsPage } from "../src/pages/FindingsPage";
import {
  getFindings,
  getResources,
  getFinding,
} from "../src/api/generated/platform";
import { setCredentials } from "../src/api/client";
import data from "./v12/events-security-reference/data.json";
vi.mock("../src/auth/AuthProvider", () => ({
  useAuth: () => ({ session: { roles: ["operator", "platform_admin"] } }),
}));
vi.mock("../src/app/ClusterContext", () => ({
  useOperationalCluster: () => ({
    clusterUid: "prod-east",
    scopeKey: "scope-a",
    invalid: false,
    candidates: [{ clusterUid: "prod-east", displayName: "华东生产集群" }],
  }),
}));
vi.mock("../src/api/generated/platform", async (original) => ({
  ...(await original<object>()),
  getFindings: vi.fn(),
  getFinding: vi.fn(),
  getResources: vi.fn(),
}));
const ok = (data: unknown) => ({ status: 200, headers: new Headers(), data });
function page() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <ConfigProvider theme={{ token: { motion: false } }}>
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <FindingsPage />
        </MemoryRouter>
      </QueryClientProvider>
    </ConfigProvider>,
  );
  return client;
}
beforeEach(() => {
  vi.clearAllMocks();
  setCredentials("event-test");
  vi.mocked(getFindings).mockResolvedValue(
    ok({
      data: data.findings.slice(0, 3),
      meta: { nextCursor: null },
    }) as never,
  );
  vi.mocked(getResources).mockResolvedValue(
    ok({ data: data.resources, meta: {} }) as never,
  );
  vi.mocked(getFinding).mockResolvedValue(
    ok({ data: data.findings[0] }) as never,
  );
});
it("reads firing and historical records with real source identities and cursor limits", async () => {
  page();
  await screen.findByText(data.findings[0].findingId);
  expect(getFindings).toHaveBeenCalledWith(
    expect.objectContaining({
      clusterUid: "prod-east",
      state: "firing",
      limit: 50,
    }),
    expect.anything(),
  );
  fireEvent.click(screen.getByRole("button", { name: "历史告警" }));
  await waitFor(() =>
    expect(getFindings).toHaveBeenLastCalledWith(
      expect.objectContaining({ state: "resolved" }),
      expect.anything(),
    ),
  );
});
it("hides cached finding fields when the detail reread is refused", async () => {
  const client = page();
  fireEvent.click((await screen.findAllByRole("button", { name: "详情" }))[0]);
  await waitFor(() =>
    expect(
      document.querySelector(".ant-drawer .v12-key-values"),
    ).not.toBeNull(),
  );
  vi.mocked(getFinding).mockResolvedValue({
    status: 403,
    headers: new Headers(),
    data: { code: "FORBIDDEN", message: "授权已撤销" },
  } as never);
  await client.invalidateQueries({ queryKey: ["finding-detail"] });
  await waitFor(() =>
    expect(document.querySelector(".ant-drawer .v12-key-values")).toBeNull(),
  );
  const drawer = document.querySelector(".ant-drawer") as HTMLElement;
  expect(
    within(drawer).queryByText(data.findings[0].sourceRegistrationId),
  ).toBeNull();
});
it("refuses export after authorization loss instead of downloading cached records", async () => {
  const create = vi.fn();
  Object.defineProperty(URL, "createObjectURL", {
    configurable: true,
    value: create,
  });
  page();
  await screen.findByText(data.findings[0].findingId);
  vi.mocked(getFindings).mockResolvedValue({
    status: 403,
    headers: new Headers(),
    data: { code: "FORBIDDEN", message: "授权已撤销" },
  } as never);
  fireEvent.click(screen.getByRole("button", { name: "导出本页" }));
  await waitFor(() => expect(getFindings).toHaveBeenCalledTimes(2));
  await screen.findByText(/授权已撤销/);
  expect(create).not.toHaveBeenCalled();
});
