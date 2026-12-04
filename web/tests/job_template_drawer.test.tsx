import { beforeEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ConfigProvider } from "antd";
import {
  JobTemplateDrawer,
  PreviewResult,
} from "../src/features/action/JobTemplates";
import { ApiError, setCredentials } from "../src/api/client";
import type { JobTemplatePreviewV1 } from "../src/api/generated/models";

const mock = vi.hoisted(() => ({
  list: vi.fn(),
  create: vi.fn(),
  revise: vi.fn(),
  preview: vi.fn(),
  resources: vi.fn(),
}));
vi.mock("../src/app/ClusterContext", () => ({
  useOperationalCluster: () => ({
    clusterUid: "orbstack",
    invalid: false,
  }),
}));
vi.mock("../src/api/generated/platform", () => ({
  listJobTemplates: mock.list,
  createJobTemplate: mock.create,
  reviseJobTemplate: mock.revise,
  previewJobTemplate: mock.preview,
  getResources: mock.resources,
}));

const template = {
  tenantId: "00000000-0000-0000-0000-000000000001",
  templateId: "00000000-0000-0000-0000-000000000002",
  clusterUid: "orbstack",
  name: "查看容器日志",
  kind: "logs",
  namespace: "apps",
  latestVersion: 2,
  status: "published",
  revision: 2,
  parameters: [],
  createdBy: "operator",
  createdAt: "2026-12-03T00:00:00Z",
  updatedAt: "2026-12-03T00:00:00Z",
};
const preview = {
  schemaVersion: "job-template-preview/v1",
  templateId: template.templateId,
  version: 2,
  status: "published",
  target: {
    canonicalId: "k8s+tenant://x/apps/pod/gateway-api-7f9c",
    name: "gateway-api-7f9c",
    namespace: "apps",
    clusterUid: "orbstack",
  },
  scope: { cluster: "orbstack", namespace: "apps" },
  params: { lines: 120 },
  command: "kubectl logs gateway-api-7f9c -n apps --tail 120",
  risk: {
    operationRisk: "medium",
    dataRisk: "D1",
    features: [],
    warnings: [],
    requiresStepUp: true,
    riskAssessmentVersion: "risk/v1",
  },
  executesNothing: true,
} as JobTemplatePreviewV1;
const ok = (data: unknown) => ({
  status: 200,
  headers: new Headers(),
  data,
});

function page() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <ConfigProvider theme={{ token: { motion: false } }}>
      <QueryClientProvider client={client}>
        <JobTemplateDrawer open onClose={() => {}} />
      </QueryClientProvider>
    </ConfigProvider>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  setCredentials("job-template-test");
  mock.list.mockResolvedValue(ok({ data: [template], meta: {} }));
  mock.resources.mockResolvedValue(
    ok({ data: [{ name: "gateway-api-7f9c", kind: "Pod" }], meta: {} }),
  );
});

it("keeps draft templates out of the use path and shows why", async () => {
  mock.list.mockResolvedValue(
    ok({ data: [{ ...template, status: "draft" }], meta: {} }),
  );
  page();
  const useButton = await screen.findByRole("button", { name: "使用模板" });
  expect(useButton).toBeDisabled();
  expect(useButton.getAttribute("title")).toBe("只能使用已发布模板。");
  expect(screen.getByRole("button", { name: "修订模板" })).toBeEnabled();
  expect(screen.queryByText("模板预览不会自动成为待执行命令。")).toBeNull();
});

// Preview result stays advisory even after the form is successfully validated.
it("renders the preview as advisory output, never an execution", () => {
  render(<PreviewResult result={preview} />);
  expect(
    screen.getByText("模板预览不会自动成为待执行命令。"),
  ).toBeInTheDocument();
  expect(
    screen.getByText(/请在命令输入区人工填写实际命令/),
  ).toBeInTheDocument();
  expect(
    screen.getByText("kubectl logs gateway-api-7f9c -n apps --tail 120"),
  ).toBeInTheDocument();
  expect(screen.getByText(/目标：gateway-api-7f9c/)).toBeInTheDocument();
  expect(
    screen.getByText(/范围：集群 orbstack · 命名空间 apps/),
  ).toBeInTheDocument();
  expect(
    screen.getByText(/适用风险：操作 medium · 数据 D1 · 执行需要二次验证/),
  ).toBeInTheDocument();
});

it("surfaces revision conflicts instead of failing silently", async () => {
  mock.revise.mockRejectedValue(
    new ApiError(409, "CONFLICT", "expectedRevision changed"),
  );
  page();
  await screen.findByText("查看容器日志");
  fireEvent.click(screen.getByRole("button", { name: "修订模板" }));
  await screen.findByText(/修订模板（新版本）/);
  fireEvent.click(
    screen.getByRole("checkbox", { name: /已核对目标、范围和变更内容/ }),
  );
  fireEvent.click(screen.getByRole("button", { name: "保存模板" }));
  await screen.findByText("模板版本已变化，请刷新后重试。");
  await waitFor(() => expect(mock.revise).toHaveBeenCalledTimes(1));
  const [, request] = mock.revise.mock.calls[0]!;
  expect(request.expectedRevision).toBe(2);
  expect(request.status).toBe("published");
});

it("requires explicit review and integer parameters before sending a version-bound preview", async () => {
  mock.preview.mockResolvedValue(ok({ data: preview }));
  page();
  fireEvent.click(await screen.findByRole("button", { name: "使用模板" }));
  const submit = await screen.findByRole("button", { name: "生成命令预览" });
  fireEvent.click(submit);
  await waitFor(() =>
    expect(screen.getByText("请核对范围并勾选确认。")).toBeVisible(),
  );
  expect(mock.preview).not.toHaveBeenCalled();
  await screen.findByRole("option", { name: "gateway-api-7f9c" });
  fireEvent.change(screen.getByLabelText(/目标资源/), {
    target: { value: "gateway-api-7f9c" },
  });
  fireEvent.change(screen.getByRole("spinbutton"), {
    target: { value: "120.5" },
  });
  fireEvent.click(screen.getByRole("checkbox", { name: /确认仅生成命令预览/ }));
  fireEvent.click(submit);
  await waitFor(() =>
    expect(
      screen.getByText("请选择当前授权目标，并填写10–500的整数行数。"),
    ).toBeVisible(),
  );
  expect(mock.preview).not.toHaveBeenCalled();
  fireEvent.change(screen.getByRole("spinbutton"), {
    target: { value: "120" },
  });
  fireEvent.click(submit);
  await waitFor(() => expect(mock.preview).toHaveBeenCalledTimes(1));
  expect(mock.preview.mock.calls[0][1]).toEqual({
    version: 2,
    target: { namespace: "apps", name: "gateway-api-7f9c" },
    params: { name: "gateway-api-7f9c", lines: 120 },
  });
  await waitFor(() =>
    expect(screen.getByText("模板预览不会自动成为待执行命令。")).toBeVisible(),
  );
});
