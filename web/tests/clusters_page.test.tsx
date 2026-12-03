// UI mechanism fixture; no database, browser visual or live authorization claim.
import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ClustersPage } from "../src/pages/admin/ClustersPage";
import { getClusters, createCluster } from "../src/api/generated/platform";
import { setNativeCredentials } from "../src/api/client";

vi.mock("../src/auth/AuthProvider", () => ({
  useAuth: () => ({
    authMode: "native",
    refresh: vi.fn(async () => {}),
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
  getClusters: vi.fn(),
  createCluster: vi.fn(),
}));

const cluster = {
  clusterId: "019a0000-0000-7000-8000-0000000000c1",
  clusterUid: "fixture-cluster",
  displayName: "生产集群",
  revision: 3,
  apiEndpointRef: "openbao://clusters/fixture/api",
  distribution: "kubeadm",
  actualVersions: { kubernetes: "v1.31.2", other: "v2.0.0" },
  capabilities: { kubernetes: true, kubevirt: false, logs: false },
};

beforeEach(() => {
  vi.clearAllMocks();
  setNativeCredentials("fixture-tenant", "fixture-csrf-key-0001");
  vi.mocked(getClusters).mockResolvedValue({
    status: 200,
    headers: new Headers(),
    data: { data: [cluster], meta: { nextCursor: null }, requestId: "unit" },
  } as never);
  vi.mocked(createCluster).mockResolvedValue({
    status: 201,
    headers: new Headers(),
    data: { data: {}, requestId: "unit" },
  } as never);
});

function renderPage() {
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <MemoryRouter>
        <ClustersPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

it("lists registered clusters", async () => {
  renderPage();
  expect(await screen.findByText("生产集群")).toBeInTheDocument();
  expect(screen.getByText("fixture-cluster")).toBeInTheDocument();
});

it("registers a cluster after step-up verification", async () => {
  renderPage();
  fireEvent.click(screen.getByRole("button", { name: "添加集群" }));
  fireEvent.change(await screen.findByLabelText("集群 UID"), {
    target: { value: "edge-01" },
  });
  fireEvent.change(screen.getByLabelText("显示名称"), {
    target: { value: "边缘集群" },
  });
  fireEvent.change(screen.getByLabelText("发行版"), {
    target: { value: "kubeadm" },
  });
  fireEvent.change(screen.getByLabelText("API 凭据引用"), {
    target: { value: "openbao://clusters/edge-01/api" },
  });
  fireEvent.change(screen.getByLabelText("Kubernetes 版本"), {
    target: { value: "v1.31.2" },
  });
  const submit = screen.getByRole("button", { name: "登记集群" });
  expect(submit).toBeDisabled();
  fireEvent.click(screen.getByText("fixture verification"));
  await waitFor(() => expect(submit).not.toBeDisabled());
  fireEvent.click(submit);
  await waitFor(() =>
    expect(createCluster).toHaveBeenCalledWith(
      {
        clusterUid: "edge-01",
        displayName: "边缘集群",
        distribution: "kubeadm",
        apiEndpointRef: "openbao://clusters/edge-01/api",
        actualVersions: { kubernetes: "v1.31.2" },
        capabilities: { kubernetes: true },
      },
      expect.anything(),
    ),
  );
});

it("edits metadata with a frozen revision and preserves extra metadata and stable identity", async () => {
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "编辑登记" }));
  expect(screen.getByLabelText("集群 UID")).toBeDisabled();
  fireEvent.change(screen.getByLabelText("显示名称"), {
    target: { value: "更名集群" },
  });
  fireEvent.change(screen.getByLabelText("Kubernetes 版本"), {
    target: { value: "v1.32.0" },
  });
  fireEvent.click(screen.getByText("fixture verification"));
  const submit = screen.getByRole("button", { name: "保存集群登记" });
  await waitFor(() => expect(submit).toBeEnabled());
  fireEvent.click(submit);
  await waitFor(() =>
    expect(createCluster).toHaveBeenCalledWith(
      {
        clusterUid: cluster.clusterUid,
        displayName: "更名集群",
        distribution: cluster.distribution,
        apiEndpointRef: cluster.apiEndpointRef,
        capabilities: cluster.capabilities,
        expectedRevision: 3,
        actualVersions: { kubernetes: "v1.32.0", other: "v2.0.0" },
      },
      expect.anything(),
    ),
  );
});

it("shows invalid registration feedback only after editing, while keeping submit disabled", async () => {
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "添加集群" }));
  const uid = screen.getByLabelText("集群 UID");
  fireEvent.blur(uid);
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  fireEvent.change(uid, { target: { value: "bad value" } });
  fireEvent.blur(uid);
  expect(screen.getByRole("alert")).toHaveTextContent("请填写集群 UID");
  expect(screen.getByRole("button", { name: "登记集群" })).toBeDisabled();
});
