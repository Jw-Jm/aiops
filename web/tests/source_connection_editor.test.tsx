import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { SourceConnectionEditor } from "../src/features/sources/SourceConnectionEditor";
import { saveSourceConnection } from "../src/api/generated/platform";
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
  saveSourceConnection: vi.fn(),
}));

beforeEach(() => {
  vi.clearAllMocks();
  setNativeCredentials("fixture-tenant", "fixture-csrf-key-0001");
  vi.mocked(saveSourceConnection).mockResolvedValue({
    status: 200,
    data: { data: {}, requestId: "unit" },
    headers: new Headers(),
  } as never);
});
const source = {
  sourceId: "019a0000-0000-7000-8000-0000000000d1",
  sourceType: "victoriametrics",
  instanceKey: "managed",
  revision: 7,
  connection: {
    endpoint: "https://existing.example",
    mode: "basic",
    configured: true,
  },
};
function form(value: Record<string, unknown> = source) {
  const done = vi.fn();
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <SourceConnectionEditor source={value} done={done} cancel={() => {}} />
    </QueryClientProvider>,
  );
  return done;
}
it("does not read back secrets and binds verification to the exact edited credentials", async () => {
  const done = form();
  expect(screen.getByLabelText("来源 HTTPS 地址")).toHaveValue(
    "https://existing.example",
  );
  expect(screen.getByLabelText("来源密码")).toHaveValue("");
  fireEvent.change(screen.getByLabelText("来源用户名"), {
    target: { value: "reader" },
  });
  fireEvent.change(screen.getByLabelText("来源密码"), {
    target: { value: "external-password" },
  });
  const submit = screen.getByRole("button", { name: "验证并保存连接" });
  expect(submit).toBeDisabled();
  fireEvent.click(screen.getByText("fixture verification"));
  await waitFor(() => expect(submit).toBeEnabled());
  fireEvent.change(screen.getByLabelText("来源 HTTPS 地址"), {
    target: { value: "https://new.example" },
  });
  await waitFor(() => expect(submit).toBeDisabled());
  fireEvent.click(screen.getByText("fixture verification"));
  await waitFor(() => expect(submit).toBeEnabled());
  fireEvent.click(submit);
  await waitFor(() => expect(done).toHaveBeenCalledOnce());
  expect(saveSourceConnection).toHaveBeenCalledWith(
    source.sourceId,
    expect.objectContaining({
      endpoint: "https://new.example",
      expectedRevision: 7,
      password: "external-password",
      username: "reader",
      token: "",
    }),
    expect.anything(),
  );
  expect(screen.getByLabelText("来源密码")).toHaveValue("");
});
it("keeps unsupported collector types explicitly unavailable", () => {
  form({ ...source, sourceType: "smart" });
  expect(screen.getByText("此类型暂不支持动态连接")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "验证并保存连接" })).toBeNull();
  expect(screen.queryByText("fixture verification")).toBeNull();
});
it("requires Kubernetes CA and explicit coordination scope before verification", () => {
  form({ ...source, sourceType: "kubernetes", connection: undefined });
  fireEvent.change(screen.getByLabelText("来源 HTTPS 地址"), {
    target: { value: "https://cluster.example" },
  });
  fireEvent.change(screen.getByLabelText("来源访问令牌"), {
    target: { value: "header.payload.signature" },
  });
  expect(screen.queryByText("fixture verification")).toBeNull();
  fireEvent.change(screen.getByLabelText("来源 CA 证书"), {
    target: { value: "fixture-ca" },
  });
  fireEvent.change(screen.getByLabelText("采集协调命名空间"), {
    target: { value: "apps" },
  });
  expect(screen.getByText("fixture verification")).toBeInTheDocument();
});
