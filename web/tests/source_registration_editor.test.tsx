import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { SourceRegistrationEditor } from "../src/features/sources/SourceRegistrationEditor";
import {
  createSourceRegistration,
  updateSourceRegistration,
} from "../src/api/generated/platform";
import { setNativeCredentials } from "../src/api/client";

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
  createSourceRegistration: vi.fn(),
  updateSourceRegistration: vi.fn(),
}));
const cluster = {
  clusterId: "019a0000-0000-7000-8000-0000000000c1",
  clusterUid: "fixture-cluster",
};
beforeEach(() => {
  vi.clearAllMocks();
  setNativeCredentials("fixture-tenant", "fixture-csrf-key-0001");
  for (const fn of [createSourceRegistration, updateSourceRegistration])
    vi.mocked(fn).mockResolvedValue({
      status: 200,
      data: { data: {}, requestId: "unit" },
      headers: new Headers(),
    } as never);
});
function form(existing?: Record<string, unknown>) {
  const done = vi.fn();
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <SourceRegistrationEditor
        cluster={cluster}
        existing={existing}
        done={done}
        cancel={() => {}}
      />
    </QueryClientProvider>,
  );
  return done;
}
it("creates explicit cluster/namespace scope only after proof and invalidates proof on edits", async () => {
  const done = form();
  for (const [label, value] of [
    ["来源标识", "new-k8s"],
    ["后端稳定标识", "backend-k8s"],
    ["凭据引用", "openbao://sources/new-k8s"],
    ["命名空间（逗号分隔）", "apps"],
  ])
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  const submit = screen.getByRole("button", { name: "登记来源" });
  expect(submit).toBeDisabled();
  fireEvent.click(screen.getByText("fixture verification"));
  await waitFor(() => expect(submit).toBeEnabled());
  fireEvent.change(screen.getByLabelText("命名空间（逗号分隔）"), {
    target: { value: "apps,other" },
  });
  await waitFor(() => expect(submit).toBeDisabled());
  fireEvent.click(screen.getByText("fixture verification"));
  await waitFor(() => expect(submit).toBeEnabled());
  fireEvent.click(submit);
  await waitFor(() => expect(done).toHaveBeenCalledOnce());
  expect(createSourceRegistration).toHaveBeenCalledWith(
    {
      sourceType: "kubernetes",
      instanceKey: "new-k8s",
      backendLogicalId: "backend-k8s",
      authRef: "openbao://sources/new-k8s",
      clusterId: cluster.clusterId,
      allowedSchemas: ["finding-envelope/v2"],
      dataScopeMapping: {
        scopes: { cluster: [cluster.clusterUid], namespace: ["apps", "other"] },
      },
    },
    expect.objectContaining({
      headers: expect.objectContaining({
        "X-Ops-Step-Up-Challenge": "fixture-proof",
      }),
    }),
  );
});
it("rejects wildcard and duplicate namespaces without creating a proof", () => {
  form();
  for (const [label, value] of [
    ["来源标识", "new-k8s"],
    ["后端稳定标识", "backend-k8s"],
    ["凭据引用", "openbao://sources/new-k8s"],
    ["命名空间（逗号分隔）", "apps,*"],
  ])
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  expect(screen.queryByText("fixture verification")).toBeNull();
  fireEvent.change(screen.getByLabelText("命名空间（逗号分隔）"), {
    target: { value: "apps,apps" },
  });
  expect(screen.queryByText("fixture verification")).toBeNull();
});
it("edits scope with frozen revision without changing identity or credentials", async () => {
  form({
    sourceId: "019a0000-0000-7000-8000-0000000000d1",
    sourceType: "kubernetes",
    instanceKey: "existing",
    backendLogicalId: "backend",
    authRef: "openbao://sources/existing",
    revision: 7,
    allowedSchemas: ["finding-envelope/v2"],
    dataScopeMapping: {
      scopes: { cluster: [cluster.clusterUid], namespace: ["apps", "other"] },
    },
  });
  expect(screen.getByLabelText("来源标识")).toBeDisabled();
  expect(screen.getByLabelText("后端稳定标识")).toBeDisabled();
  fireEvent.change(screen.getByLabelText("命名空间（逗号分隔）"), {
    target: { value: "apps" },
  });
  fireEvent.click(screen.getByText("fixture verification"));
  const submit = screen.getByRole("button", { name: "保存来源范围" });
  await waitFor(() => expect(submit).toBeEnabled());
  fireEvent.click(submit);
  await waitFor(() =>
    expect(updateSourceRegistration).toHaveBeenCalledWith(
      "019a0000-0000-7000-8000-0000000000d1",
      {
        expectedRevision: 7,
        allowedSchemas: ["finding-envelope/v2"],
        dataScopeMapping: {
          scopes: { cluster: [cluster.clusterUid], namespace: ["apps"] },
        },
      },
      expect.anything(),
    ),
  );
});
