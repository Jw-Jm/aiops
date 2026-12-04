import { vi, it, expect } from "vitest";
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
import { EvidencePanel } from "../src/features/evidence/EvidencePanel";
import {
  getEvidence,
  getIncidentEvidence,
} from "../src/api/generated/platform";
import { setCredentials } from "../src/api/client";
import data from "./v12/incidents-security-reference/data.json";
vi.mock("../src/auth/AuthProvider", () => ({
  useAuth: () => ({ session: { subject: "operator" } }),
}));
vi.mock("../src/app/ClusterContext", () => ({
  useOperationalCluster: () => ({ scopeKey: "test-scope" }),
}));
vi.mock("../src/api/generated/platform", async (original) => ({
  ...(await original<object>()),
  getEvidence: vi.fn(),
  getIncidentEvidence: vi.fn(),
}));
const ok = (body: unknown) => ({
  status: 200,
  headers: new Headers(),
  data: body,
});
it("filters only the loaded page and hides cached facts/copy after a denied detail reread", async () => {
  setCredentials("TEST");
  vi.mocked(getIncidentEvidence).mockResolvedValue(
    ok({ data: data.evidence, meta: {} }) as never,
  );
  vi.mocked(getEvidence).mockResolvedValue(
    ok({ data: data.evidence[0] }) as never,
  );
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <ConfigProvider theme={{ token: { motion: false } }}>
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <EvidencePanel incidentId={data.incidents[0].incidentId} />
        </MemoryRouter>
      </QueryClientProvider>
    </ConfigProvider>,
  );
  await screen.findByText(data.evidence[0].evidenceId);
  fireEvent.change(screen.getByLabelText("筛选本页证据"), {
    target: { value: data.evidence[0].evidenceId },
  });
  expect(screen.getByText(/本页匹配 1 \/ 3 份/)).toBeVisible();
  expect(getIncidentEvidence).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByRole("button", { name: "查看证据" }));
  await screen.findByText(data.evidence[0].factSlice.message);
  vi.mocked(getEvidence).mockResolvedValue({
    status: 403,
    headers: new Headers(),
    data: { code: "FORBIDDEN", message: "scope revoked" },
  } as never);
  await client.invalidateQueries({ queryKey: ["evidence"] });
  await waitFor(() =>
    expect(screen.queryByText(data.evidence[0].factSlice.message)).toBeNull(),
  );
  const drawer = document.querySelector(".ant-drawer") as HTMLElement;
  expect(
    within(drawer).queryByRole("button", { name: "复制证据内容" }),
  ).toBeNull();
});
