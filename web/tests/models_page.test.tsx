// UI mechanism fixture; no database, browser visual or live authorization claim.
import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ModelsPage } from "../src/pages/admin/ModelsPage";
import {
  getModelConnections,
  createModelConnection,
  updateModelConnection,
  testModelConnection,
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
  getModelConnections: vi.fn(),
  createModelConnection: vi.fn(),
  updateModelConnection: vi.fn(),
  testModelConnection: vi.fn(),
}));

const connection = {
  connectionId: "019a0000-0000-7000-8000-0000000000d1",
  revision: 3,
  baseURL: "http://127.0.0.1:18081/v1",
  modelID: "Qwen3-32B",
  contextWindow: {
    value: 32768,
    source: "administrator_entered",
    providerReportedMax: null,
  },
  credential: {
    store: "openbao",
    vaultPathRef: "secret://model/019a0000-0000-7000-8000-0000000000d1",
    configured: true,
  },
  connection: {
    state: "passed",
    checkedAt: "2026-11-26T00:00:00Z",
    failureCode: null,
  },
  admission: {
    state: "unknown",
    evidenceDigest: null,
    profileReference: null,
    evaluatedAt: "2026-11-26T00:00:00Z",
    taskKinds: null,
  },
  enabled: true,
  lastTest: null,
  updatedAt: "2026-11-26T00:00:00Z",
};

beforeEach(() => {
  vi.clearAllMocks();
  setNativeCredentials("fixture-tenant", "fixture-csrf-key-0001");
  vi.mocked(getModelConnections).mockResolvedValue({
    status: 200,
    headers: new Headers(),
    data: { data: [connection], meta: { nextCursor: null }, requestId: "unit" },
  } as never);
  vi.mocked(createModelConnection).mockResolvedValue({
    status: 201,
    headers: new Headers(),
    data: { data: connection, requestId: "unit" },
  } as never);
  vi.mocked(updateModelConnection).mockResolvedValue({
    status: 200,
    headers: new Headers(),
    data: { data: connection, requestId: "unit" },
  } as never);
});

function renderPage() {
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <ModelsPage />
    </QueryClientProvider>,
  );
}

it("lists connections with separated connection and admission states", async () => {
  renderPage();
  expect(
    await screen.findByRole("heading", { name: "Qwen3-32B" }),
  ).toBeInTheDocument();
  expect(screen.getByText("已连接")).toBeInTheDocument();
  expect(screen.getByText("未准入")).toBeInTheDocument();
  expect(screen.getByText("已配置 · 内容不显示")).toBeInTheDocument();
  expect(screen.getByText("32,768 词元")).toBeInTheDocument();
  expect(
    screen.getByText("可用于：未获运行准入；连接测试不改变准入"),
  ).toBeInTheDocument();
  expect(screen.getByText("编辑配置")).toBeInTheDocument();
  expect(screen.getByText("重新测试")).toBeInTheDocument();
  expect(screen.getByText("停用")).toBeInTheDocument();
});

it("shows the registered empty state when no connection exists", async () => {
  vi.mocked(getModelConnections).mockResolvedValue({
    status: 200,
    headers: new Headers(),
    data: { data: [], meta: { nextCursor: null }, requestId: "unit" },
  } as never);
  renderPage();
  expect(await screen.findByText("暂无匹配模型")).toBeInTheDocument();
  expect(
    screen.getByText("调整搜索条件，或接入一个模型服务。"),
  ).toBeInTheDocument();
});

it("creates a connection through the four-field dialog after step-up", async () => {
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "＋ 接入模型" }));
  fireEvent.change(await screen.findByLabelText("服务地址"), {
    target: { value: "http://127.0.0.1:18082/v1" },
  });
  fireEvent.change(screen.getByLabelText("模型 ID"), {
    target: { value: "Qwen3-8B" },
  });
  fireEvent.change(screen.getByLabelText("新的 API Key"), {
    target: { value: "fixture-model-key" },
  });
  const submit = screen.getByRole("button", { name: "测试并接入" });
  expect(submit).toBeDisabled();
  fireEvent.click(screen.getByText("fixture verification"));
  await waitFor(() => expect(submit).not.toBeDisabled());
  fireEvent.click(submit);
  await waitFor(() =>
    expect(createModelConnection).toHaveBeenCalledWith(
      {
        baseURL: "http://127.0.0.1:18082/v1",
        modelID: "Qwen3-8B",
        contextWindow: null,
        credential: { action: "replace", apiKey: "fixture-model-key" },
        expectedRevision: null,
      },
      expect.anything(),
    ),
  );
  expect(await screen.findByText("模型已接入")).toBeInTheDocument();
  expect(screen.getByText("测试通过")).toBeInTheDocument();
});

it("rejects an external address before any request is sent", async () => {
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "＋ 接入模型" }));
  fireEvent.change(await screen.findByLabelText("服务地址"), {
    target: { value: "https://api.example.com/v1" },
  });
  fireEvent.change(screen.getByLabelText("模型 ID"), {
    target: { value: "gpt-x" },
  });
  fireEvent.change(screen.getByLabelText("新的 API Key"), {
    target: { value: "fixture-model-key" },
  });
  expect(
    screen.getByText(
      "请输入内网或 .svc.cluster.local 的 /v1 地址；地址不能包含账号、密钥或查询参数。",
    ),
  ).toBeInTheDocument();
  expect(
    screen.getByRole("button", { name: "测试并接入" }),
  ).toBeDisabled();
  expect(createModelConnection).not.toHaveBeenCalled();
});

it("keeps the form open with the failed check detail when the real test fails", async () => {
  vi.mocked(createModelConnection).mockResolvedValue({
    status: 409,
    headers: new Headers(),
    data: {
      code: "CONFLICT",
      message: "测试未通过，尚未保存本次配置。",
      requestId: "unit",
      retryable: false,
      details: {
        connectionState: "failed",
        failureCode: "unreachable",
        checks: [
          { name: "reachability", state: "failed", detail: "服务连接失败" },
        ],
      },
    },
  } as never);
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "＋ 接入模型" }));
  fireEvent.change(await screen.findByLabelText("服务地址"), {
    target: { value: "http://127.0.0.1:18083/v1" },
  });
  fireEvent.change(screen.getByLabelText("模型 ID"), {
    target: { value: "Qwen3-8B" },
  });
  fireEvent.change(screen.getByLabelText("新的 API Key"), {
    target: { value: "fixture-model-key" },
  });
  fireEvent.click(screen.getByText("fixture verification"));
  await waitFor(() =>
    expect(
      screen.getByRole("button", { name: "测试并接入" }),
    ).not.toBeDisabled(),
  );
  fireEvent.click(screen.getByRole("button", { name: "测试并接入" }));
  expect(await screen.findByText("测试未通过，尚未保存本次配置。")).toBeInTheDocument();
  expect(screen.getByText("服务连接失败")).toBeInTheDocument();
  expect(screen.queryByText("模型已接入")).not.toBeInTheDocument();
});

it("disables a connection through the confirm flow and the stored revision", async () => {
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "停用" }));
  expect(await screen.findByText("停用此模型？")).toBeInTheDocument();
  fireEvent.click(screen.getByText("fixture verification"));
  // antd keeps closing dialogs in the DOM during jsdom transitions, so the
  // confirm button is identified as the latest enabled 停用 button.
  // antd renders two-character button labels with an inner space.
  const confirm = await waitFor(() => {
    const buttons = screen
      .getAllByRole("button", { name: /停\s*用/ })
      .filter((b) => !(b as HTMLButtonElement).disabled);
    expect(buttons.length).toBeGreaterThan(0);
    return buttons[buttons.length - 1];
  });
  fireEvent.click(confirm);
  await waitFor(() =>
    expect(updateModelConnection).toHaveBeenCalledWith(
      connection.connectionId,
      {
        baseURL: connection.baseURL,
        modelID: connection.modelID,
        contextWindow: 32768,
        credential: { action: "keep" },
        expectedRevision: 3,
        enabled: false,
      },
      expect.anything(),
    ),
  );
});

it("runs the stored-configuration re-test with its own bound proof", async () => {
  vi.mocked(testModelConnection).mockResolvedValue({
    status: 200,
    headers: new Headers(),
    data: {
      data: {
        testId: "019a0000-0000-7000-8000-0000000000e1",
        connectionId: connection.connectionId,
        connectionState: "failed",
        protocol: { detected: "openai_compatible", taskProtocolSupported: null },
        checks: [
          { name: "reachability", state: "failed", detail: "测试超时" },
        ],
        testedAt: "2026-11-26T00:00:00Z",
      },
      requestId: "unit",
    },
  } as never);
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "重新测试" }));
  expect(await screen.findByText("开始测试")).toBeInTheDocument();
  fireEvent.click(screen.getByText("fixture verification"));
  const start = await screen.findByRole("button", { name: "开始测试" });
  await waitFor(() => expect(start).not.toBeDisabled());
  fireEvent.click(start);
  await waitFor(() =>
    expect(testModelConnection).toHaveBeenCalledWith(
      connection.connectionId,
      { expectedRevision: 3 },
      expect.anything(),
    ),
  );
  expect(await screen.findByText("测试未通过")).toBeInTheDocument();
});

it("filters by model ID and resets the filter", async () => {
  renderPage();
  expect(await screen.findByRole("heading", { name: "Qwen3-32B" })).toBeInTheDocument();
  const search = screen.getByLabelText("搜索模型");
  fireEvent.change(search, { target: { value: "no-match" } });
  fireEvent.click(screen.getByRole("button", { name: "搜 索" }));
  await waitFor(() =>
    expect(screen.queryByRole("heading", { name: "Qwen3-32B" })).not.toBeInTheDocument(),
  );
  expect(screen.getByText("暂无匹配模型")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: /重\s*置/ }));
  await waitFor(() =>
    expect(screen.getByRole("heading", { name: "Qwen3-32B" })).toBeInTheDocument(),
  );
});

it("opens the edit dialog with the stored configuration", async () => {
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "编辑配置" }));
  const endpoint = await screen.findByLabelText("服务地址");
  expect((endpoint as HTMLInputElement).value).toBe(connection.baseURL);
  expect((screen.getByLabelText("模型 ID") as HTMLInputElement).value).toBe(
    connection.modelID,
  );
  expect(
    await screen.findByText("当前凭据（已配置）"),
  ).toBeInTheDocument();
  fireEvent.change(screen.getByLabelText("上下文长度（词元）"), {
    target: { value: "16384" },
  });
  fireEvent.click(screen.getByText("fixture verification"));
  const save = screen.getByRole("button", { name: "测试并保存" });
  await waitFor(() => expect(save).not.toBeDisabled());
  fireEvent.click(save);
  await waitFor(() =>
    expect(updateModelConnection).toHaveBeenCalledWith(
      connection.connectionId,
      {
        baseURL: connection.baseURL,
        modelID: connection.modelID,
        contextWindow: 16384,
        credential: { action: "keep" },
        expectedRevision: connection.revision,
      },
      expect.anything(),
    ),
  );
});

it("shows the bounded testing state while the real probe runs", async () => {
  let release: (value: unknown) => void = () => {};
  const gate = new Promise((resolve) => {
    release = resolve;
  });
  vi.mocked(createModelConnection).mockImplementation(
    () => gate as never,
  );
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "＋ 接入模型" }));
  fireEvent.change(await screen.findByLabelText("服务地址"), {
    target: { value: "http://127.0.0.1:18082/v1" },
  });
  fireEvent.change(screen.getByLabelText("模型 ID"), {
    target: { value: "Qwen3-8B" },
  });
  fireEvent.change(screen.getByLabelText("新的 API Key"), {
    target: { value: "fixture-model-key" },
  });
  fireEvent.click(screen.getByText("fixture verification"));
  const submit = screen.getByRole("button", { name: "测试并接入" });
  await waitFor(() => expect(submit).not.toBeDisabled());
  fireEvent.click(submit);
  expect(
    await screen.findByText(
      "正在检查服务连接、访问凭据、模型 ID、上下文与可用任务…",
    ),
  ).toBeInTheDocument();
  expect(screen.getByLabelText("服务地址")).toBeDisabled();
  release({ status: 201, headers: new Headers(), data: { data: connection, requestId: "unit" } });
});

it("reports a measured context ceiling instead of saving the overclaim", async () => {
  vi.mocked(createModelConnection).mockResolvedValue({
    status: 400,
    headers: new Headers(),
    data: {
      code: "INVALID_ARGUMENT",
      message: "上下文长度超过该模型实际支持的 32768 词元，请调低后重试。",
      requestId: "unit",
      retryable: false,
    },
  } as never);
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "＋ 接入模型" }));
  fireEvent.change(await screen.findByLabelText("服务地址"), {
    target: { value: "http://127.0.0.1:18084/v1" },
  });
  fireEvent.change(screen.getByLabelText("模型 ID"), {
    target: { value: "Qwen3-8B" },
  });
  fireEvent.change(screen.getByLabelText("新的 API Key"), {
    target: { value: "fixture-model-key" },
  });
  fireEvent.change(screen.getByLabelText("上下文长度（词元）"), {
    target: { value: "65536" },
  });
  fireEvent.click(screen.getByText("fixture verification"));
  const submit = screen.getByRole("button", { name: "测试并接入" });
  await waitFor(() => expect(submit).not.toBeDisabled());
  fireEvent.click(submit);
  expect(
    await screen.findByText(/上下文长度超过该模型实际支持的 32768 词元/),
  ).toBeInTheDocument();
  expect(screen.queryByText("模型已接入")).not.toBeInTheDocument();
});

it("allows only the trusted DeepSeek endpoint/model pair and still requires proof", async () => {
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "＋ 接入模型" }));
  fireEvent.change(await screen.findByLabelText("服务地址"), { target: { value: "https://api.deepseek.com/v1" } });
  fireEvent.change(screen.getByLabelText("模型 ID"), { target: { value: "deepseek-v4-pro" } });
  fireEvent.change(screen.getByLabelText("新的 API Key"), { target: { value: "fixture-hosted-key" } });
  expect(screen.getByRole("button", { name: "测试并接入" })).toBeDisabled();
  expect(screen.getByText("受信 DeepSeek 地址仅支持 deepseek-flash。")).toBeInTheDocument();
  expect(screen.queryByText("fixture verification")).not.toBeInTheDocument();
  fireEvent.change(screen.getByLabelText("模型 ID"), { target: { value: "deepseek-flash" } });
  expect(screen.getByRole("button", { name: "测试并接入" })).toBeDisabled();
  fireEvent.click(screen.getByText("fixture verification"));
  await waitFor(() => expect(screen.getByRole("button", { name: "测试并接入" })).not.toBeDisabled());
  fireEvent.click(screen.getByRole("button", { name: "测试并接入" }));
  await waitFor(() => expect(createModelConnection).toHaveBeenCalledWith(expect.objectContaining({baseURL:"https://api.deepseek.com/v1",modelID:"deepseek-flash"}),expect.anything()));
});
