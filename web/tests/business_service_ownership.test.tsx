// UI state-machine checks with a native Select stand-in; browser pixels and
// live authorization are separate acceptance dimensions.
import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { BusinessServicesEntry, ResourceServiceSummary, ServiceEditor } from "../src/features/business-services/Ownership";
import { ApiError, setNativeCredentials } from "../src/api/client";
import { createBusinessService, getBusinessServiceMemberCandidates, getBusinessServices, getIncidents, getResources, updateBusinessService } from "../src/api/generated/platform";
import type { BusinessServiceViewV1, ResourceEntityV2 } from "../src/api/generated/models";

vi.mock("../src/app/ClusterContext", () => ({
  useOperationalCluster: () => ({ clusterUid: "cluster-a", invalid: false, scopeKey: "scope-a" }),
  useClusterDraft: vi.fn(),
}));
vi.mock("antd", async (original) => ({
  ...(await original<object>()),
  Select: ({ id, value, options, disabled, onChange }: {
    id: string; value: string[]; options: { value: string; label: string; disabled?: boolean }[]; disabled: boolean; onChange: (value: string[]) => void;
  }) => <select id={id} multiple value={value} disabled={disabled} onChange={(event) => onChange([...event.currentTarget.selectedOptions].map((option) => option.value))}>
    {options.map((option) => <option key={option.value} value={option.value} disabled={option.disabled}>{option.label}</option>)}
  </select>,
}));
vi.mock("../src/api/generated/platform", async (original) => ({
  ...(await original<object>()),
  createBusinessService: vi.fn(), updateBusinessService: vi.fn(), getBusinessServices: vi.fn(),
  getBusinessServiceMemberCandidates: vi.fn(), getResources: vi.fn(), getIncidents: vi.fn(),
}));

const first = "k8s+v1://tenant/cluster-a/core/Pod/uid-first";
const second = "k8s+v1://tenant/cluster-a/core/Pod/uid-second";
const owner = "019a0000-0000-7000-8000-000000000001";
const resource = { canonicalId: first, name: "pod-one", kind: "Pod", namespace: "apps", attributes: {} } as ResourceEntityV2;
const service: BusinessServiceViewV1 = {
  tenantId: "tenant", serviceId: "019a0000-0000-7000-8000-000000000002", clusterUid: "cluster-a",
  namespaceScope: ["apps"], name: "payments", environment: "production", team: "payments team", revision: 3,
  resources: [{ canonicalId: first, name: "pod-one", kind: "Pod", namespace: "apps", state: "observed", lastObservedAt: "2026-12-01T00:00:00Z" }],
  responsibleMembers: [{ userId: owner, displayName: "Lin Wei", state: "eligible" }],
  createdAt: "2026-12-01T00:00:00Z", updatedAt: "2026-12-01T00:00:00Z",
};
const response = (data: unknown, status = 200) => ({ status, headers: new Headers(), data });
function mount(node: React.ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(<MemoryRouter><QueryClientProvider client={client}>{node}</QueryClientProvider></MemoryRouter>);
}
beforeEach(() => {
  vi.clearAllMocks();
  setNativeCredentials("tenant", "fixture-csrf-business");
  vi.mocked(getResources).mockResolvedValue(response({ data: [resource, { ...resource, canonicalId: second, name: "pod-two" }], meta: {}, requestId: "fixture" }) as never);
  vi.mocked(getBusinessServiceMemberCandidates).mockResolvedValue(response({ data: [{ userId: owner, displayName: "Lin Wei", state: "eligible" }], meta: { nextCursor: null }, requestId: "fixture" }) as never);
  vi.mocked(getBusinessServices).mockResolvedValue(response({ data: [service], meta: { nextCursor: null }, requestId: "fixture" }) as never);
  vi.mocked(createBusinessService).mockResolvedValue(response({ data: service, requestId: "fixture" }, 201) as never);
  vi.mocked(updateBusinessService).mockResolvedValue(response({ data: { ...service, revision: 4 }, requestId: "fixture" }) as never);
  vi.mocked(getIncidents).mockResolvedValue(response({ data: [], meta: {}, requestId: "fixture" }) as never);
});

async function fillCreate() {
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("服务名称"), "payments");
  await user.type(screen.getByLabelText("环境"), "production");
  await user.type(screen.getByLabelText("责任团队"), "payments team");
  await screen.findByRole("option", { name: "pod-one（Pod / apps）" });
  await user.selectOptions(screen.getByLabelText("关联资源"), first);
  await screen.findByRole("option", { name: "Lin Wei" });
  await user.selectOptions(screen.getByLabelText("负责人"), owner);
  await user.click(screen.getByLabelText("已核对目标、范围和变更内容。"));
  return user;
}

it("validates empty input without posting or inventing a selected target", async () => {
  mount(<ServiceEditor close={vi.fn()} reload={vi.fn()} />);
  fireEvent.click(screen.getByText("保存归属"));
  expect(await screen.findByText(/请填写服务、环境/)).toBeInTheDocument();
  expect(getBusinessServiceMemberCandidates).not.toHaveBeenCalled();
  expect(createBusinessService).not.toHaveBeenCalled();
  expect(screen.getByLabelText("环境")).toHaveValue("");
});

it("creates only the explicitly selected stable resource and eligible owner with CSRF", async () => {
  const close = vi.fn(); mount(<ServiceEditor close={close} reload={vi.fn()} />);
  const user = await fillCreate(); await user.click(screen.getByText("保存归属"));
  await waitFor(() => expect(close).toHaveBeenCalledOnce());
  expect(createBusinessService).toHaveBeenCalledWith(expect.objectContaining({ clusterUid: "cluster-a", resourceCanonicalIds: [first], responsibleUserIds: [owner] }), expect.objectContaining({ headers: expect.objectContaining({ "X-CSRF-Token": "fixture-csrf-business", "Idempotency-Key": expect.any(String) }) }));
});

it("keeps the same request identity after an uncertain save and locks its content", async () => {
  vi.mocked(createBusinessService).mockRejectedValueOnce(new TypeError("network interrupted"));
  const close = vi.fn(); mount(<ServiceEditor close={close} reload={vi.fn()} />);
  const user = await fillCreate(); await user.click(screen.getByText("保存归属"));
  expect(await screen.findByText(/保存结果尚未确认/)).toBeInTheDocument();
  expect(screen.getByLabelText("服务名称")).toBeDisabled();
  await user.click(screen.getByText("核对保存结果"));
  await waitFor(() => expect(close).toHaveBeenCalledOnce());
  const calls = vi.mocked(createBusinessService).mock.calls;
  expect(calls).toHaveLength(2);
  expect(calls[1][0]).toEqual(calls[0][0]);
  expect((calls[1][1]?.headers as Record<string, string>)["Idempotency-Key"]).toEqual((calls[0][1]?.headers as Record<string, string>)["Idempotency-Key"]);
});

it("keeps stale edits for inspection and requires an explicit refresh", async () => {
  vi.mocked(updateBusinessService).mockRejectedValueOnce(new ApiError(409, "STALE_CONTEXT", "changed"));
  const close = vi.fn(), reload = vi.fn(); mount(<ServiceEditor initial={service} close={close} reload={reload} />);
  await screen.findByRole("option", { name: "Lin Wei" });
  const user = userEvent.setup(); await user.type(screen.getByLabelText("责任团队"), " changed");
  await user.click(screen.getByLabelText("已核对目标、范围和变更内容。"));
  await user.click(screen.getByText("保存归属"));
  expect(await screen.findByText(/归属或查询版本已变化/)).toBeInTheDocument();
  expect(updateBusinessService).toHaveBeenCalledWith(service.serviceId, expect.objectContaining({ expectedRevision: 3 }), expect.anything());
  expect(updateBusinessService).toHaveBeenCalledOnce(); expect(close).not.toHaveBeenCalled();
  await user.click(screen.getByText("重新读取")); expect(reload).toHaveBeenCalledOnce();
});

it("clears the old member selection when resource scope changes", async () => {
  mount(<ServiceEditor initial={service} close={vi.fn()} reload={vi.fn()} />);
  await screen.findByRole("option", { name: "pod-two（Pod / apps）" });
  const user = userEvent.setup(); await user.selectOptions(screen.getByLabelText("关联资源"), second);
  expect([...(screen.getByLabelText("负责人") as HTMLSelectElement).selectedOptions]).toHaveLength(0);
  await user.click(screen.getByText("保存归属")); expect(updateBusinessService).not.toHaveBeenCalled();
});

it("unlinks the last resource while asking candidates against the existing service boundary", async () => {
  mount(<ServiceEditor initial={service} close={vi.fn()} reload={vi.fn()} />);
  await screen.findByRole("option", { name: "Lin Wei" });
  const user = userEvent.setup(); await user.deselectOptions(screen.getByLabelText("关联资源"), first);
  await waitFor(() => expect(getBusinessServiceMemberCandidates).toHaveBeenCalledWith(expect.objectContaining({ serviceId: service.serviceId, canonicalIds: [] }), expect.anything()));
  await user.selectOptions(screen.getByLabelText("负责人"), owner);
  await user.click(screen.getByLabelText("已核对目标、范围和变更内容。")); await user.click(screen.getByText("保存归属"));
  await waitFor(() => expect(updateBusinessService).toHaveBeenCalledWith(service.serviceId, expect.objectContaining({ resourceCanonicalIds: [], expectedRevision: 3 }), expect.anything()));
});

it("does not turn a failed ownership query into an empty-service statement", async () => {
  vi.mocked(getBusinessServices).mockRejectedValueOnce(new ApiError(503, "SOURCE_DEGRADED", "unavailable"));
  mount(<ResourceServiceSummary resource={resource} />);
  expect(await screen.findByText(/暂时无法读取或保存业务归属/)).toBeInTheDocument();
  expect(screen.queryByText("当前资源未关联业务服务")).not.toBeInTheDocument();
});

it("uses the service filter for related incident reads instead of inferring from names", async () => {
  mount(<BusinessServicesEntry />); fireEvent.click(screen.getByText("服务与责任归属"));
  fireEvent.click(await screen.findByText("相关故障"));
  expect(await screen.findByText("当前关联资源暂无可见故障")).toBeInTheDocument();
  expect(getIncidents).toHaveBeenCalledWith(expect.objectContaining({ clusterUid: "cluster-a", businessServiceId: service.serviceId }), expect.anything());
});

it("uses the original confirmation-only validation when all authorized fields are ready", async () => {
  mount(<ServiceEditor initial={service} close={vi.fn()} reload={vi.fn()} />);
  await screen.findByRole("option", { name: "Lin Wei" });
  fireEvent.click(screen.getByText("保存归属"));
  expect(await screen.findByText("请核对范围并勾选确认。")).toBeInTheDocument();
  expect(updateBusinessService).not.toHaveBeenCalled();
});

it("keeps absent incident severity explicit rather than manufacturing an assessment", async () => {
  vi.mocked(getIncidents).mockResolvedValueOnce(
    response({
      data: [
        {
          incidentId: "fixture-incident",
          state: "open",
          updatedAt: "2026-12-02T01:40:00Z",
        },
      ],
      meta: {},
      requestId: "fixture",
    }) as never,
  );
  mount(<BusinessServicesEntry />);
  fireEvent.click(screen.getByText("服务与责任归属"));
  fireEvent.click(await screen.findByText("相关故障"));
  expect(
    await screen.findByRole("columnheader", { name: "严重度" }),
  ).toBeInTheDocument();
  expect(screen.getByText("未提供")).toBeInTheDocument();
  expect(screen.getByText("待处理")).toBeInTheDocument();
  expect(screen.queryByText("可能根因")).not.toBeInTheDocument();
});
