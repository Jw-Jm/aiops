import { it, expect, vi, afterEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { setNativeCredentials, clearCredentials } from "../src/api/client";
import type { IncidentV2 } from "../src/api/generated/models";
import { InvestigationPanel } from "../src/features/investigation/InvestigationPanel";
const api = vi.hoisted(() => ({
  cancel: vi.fn(),
  create: vi.fn(),
  history: vi.fn(),
  job: vi.fn(),
  steps: vi.fn(),
}));
vi.mock("../src/auth/AuthProvider", () => ({
  useAuth: () => ({ session: { subject: "user:reader" } }),
}));
vi.mock("../src/features/investigation/useInvestigationStream", () => ({
  useInvestigationStream: () => ({ status: "idle", reconnect: vi.fn() }),
}));
vi.mock("../src/api/generated/platform", () => ({
  createInvestigation: api.create,
  cancelInvestigation: api.cancel,
  getIncidentInvestigations: api.history,
  getInvestigation: api.job,
  getInvestigationSteps: api.steps,
}));
afterEach(() => clearCredentials());

it("routes new incident investigations to the bound assistant and retains legacy history without admitting a v2 job", async () => {
  setNativeCredentials("tenant", "csrf");
  const reply = (data: unknown) =>
    Promise.resolve({ status: 200, data: { data, requestId: "test" } });
  api.history.mockImplementation(() => reply([]));
  api.create.mockClear();
  function Location() {
    const location = useLocation();
    return (
      <span data-testid="investigation-location">
        {location.pathname + location.search}
      </span>
    );
  }
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <MemoryRouter initialEntries={["/incident"]}>
        <Location />
        <InvestigationPanel
          incident={{ incidentId: "incident", revision: 1 } as IncidentV2}
          assistantHref="/assistant?incidentId=incident&clusterUid=cluster"
        />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  expect(await screen.findByText("同一故障的历史调查")).toBeInTheDocument();
  expect(screen.queryByLabelText("调查重点")).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "开始智能调查" }));
  expect(screen.getByTestId("investigation-location")).toHaveTextContent(
    "/assistant?incidentId=incident&clusterUid=cluster",
  );
  expect(api.create).not.toHaveBeenCalled();
});
it("retains the mapped investigation result and evidence while refusing cancellation of the old owner task", async () => {
  setNativeCredentials("tenant", "csrf");
  const reply = (data: unknown) =>
    Promise.resolve({ status: 200, data: { data, requestId: "test" } });
  api.history.mockImplementation(() => reply([]));
  api.steps.mockImplementation(() => reply([]));
  api.job.mockImplementation(() =>
    reply({
      jobId: "old-job",
      incidentId: "incident",
      subject: "legacy-owner",
      state: "running",
      triggerRevision: 1,
      budget: {},
      budgetConsumed: {},
      budgetReserved: {},
      result: { summary: "保留的旧调查", evidenceRefs: ["old-evidence"] },
    }),
  );
  const onEvidence = vi.fn();
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <MemoryRouter initialEntries={["/incident?jobId=old-job"]}>
        <InvestigationPanel
          incident={{ incidentId: "incident", revision: 1 } as IncidentV2}
          onEvidence={onEvidence}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  expect(await screen.findByText("历史调查只读")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "取消调查" })).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "取消调查" }));
  expect(api.cancel).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: /查看结果证据/ }));
  expect(onEvidence).toHaveBeenCalledWith("old-evidence");
});

it("sends the focus and budget tightening with the manual trigger and projects the stored focus", async () => {
  setNativeCredentials("tenant", "csrf");
  const reply = (data: unknown) =>
    Promise.resolve({ status: 200, data: { data, requestId: "test" } });
  api.history.mockImplementation(() => reply([]));
  api.steps.mockImplementation(() => reply([]));
  api.job.mockImplementation(() =>
    reply({
      jobId: "focus-job",
      incidentId: "incident",
      subject: "user:reader",
      state: "succeeded",
      triggerRevision: 1,
      budget: {},
      budgetConsumed: {},
      budgetReserved: {},
      focus: "内存通道与节点运行环境",
      result: { summary: "已完成", evidenceRefs: [] },
    }),
  );
  api.create.mockImplementation(() =>
    Promise.resolve({
      status: 202,
      data: {
        data: { jobId: "focus-job", state: "queued" },
        requestId: "test",
      },
    }),
  );
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <MemoryRouter initialEntries={["/incident"]}>
        <InvestigationPanel
          incident={{ incidentId: "incident", revision: 1 } as IncidentV2}
          onEvidence={vi.fn()}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  fireEvent.change(screen.getByLabelText("调查重点"), {
    target: { value: "优先核对内存通道" },
  });
  fireEvent.change(screen.getByLabelText("收紧时长秒"), {
    target: { value: "120" },
  });
  fireEvent.click(screen.getByRole("button", { name: "开始智能调查" }));
  await waitFor(() =>
    expect(api.create).toHaveBeenCalledWith(
      "incident",
      {
        triggerRevision: 1,
        triggerKind: "manual",
        focus: "优先核对内存通道",
        tightening: { durationSeconds: 120 },
      },
      expect.anything(),
    ),
  );
  expect(
    await screen.findByText(/本次调查重点：内存通道与节点运行环境/),
  ).toBeInTheDocument();
});

it("rejects out-of-range tightening locally without calling the API", async () => {
  setNativeCredentials("tenant", "csrf");
  const reply = (data: unknown) =>
    Promise.resolve({ status: 200, data: { data, requestId: "test" } });
  api.history.mockImplementation(() => reply([]));
  api.steps.mockImplementation(() => reply([]));
  api.job.mockImplementation(() => reply({}));
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <MemoryRouter initialEntries={["/incident"]}>
        <InvestigationPanel
          incident={{ incidentId: "incident", revision: 1 } as IncidentV2}
          onEvidence={vi.fn()}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  fireEvent.change(screen.getByLabelText("收紧工具调用次数"), {
    target: { value: "999" },
  });
  fireEvent.click(screen.getByRole("button", { name: "开始智能调查" }));
  await waitFor(() =>
    expect(
      screen.getByText("工具调用收紧必须是 1–40 的整数"),
    ).toBeInTheDocument(),
  );
  expect(api.create).not.toHaveBeenCalled();
});

// W4: a unified entry job (investigation-job/v3) of the same incident is
// opened as the read-only unified detail of exactly that conversation, turn
// and job. The primary history entry opens it directly. No new job is
// started, no model is called and the legacy result view is never entered.
it("opens the unified detail of a v3 history entry of the same incident", async () => {
  setNativeCredentials("tenant", "csrf");
  const reply = (data: unknown) =>
    Promise.resolve({ status: 200, data: { data, requestId: "test" } });
  api.history.mockImplementation(() =>
    reply([
      {
        jobId: "job-v3",
        schemaVersion: "investigation-job/v3",
        state: "succeeded",
        triggerRevision: 2,
        conversationId: "conversation-9",
        turnId: "turn-9",
      },
    ]),
  );
  api.create.mockClear();
  api.job.mockClear();
  function Location() {
    const location = useLocation();
    return (
      <span data-testid="investigation-location">
        {location.pathname + location.search}
      </span>
    );
  }
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <MemoryRouter initialEntries={["/incident"]}>
        <Location />
        <InvestigationPanel
          incident={{ incidentId: "incident", revision: 1 } as IncidentV2}
          assistantHref="/assistant?incidentId=incident&clusterUid=cluster"
        />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  // The primary history entry of the v3 job is the unified detail itself.
  const primary = await screen.findByRole("button", { name: /故障版本 2/ });
  fireEvent.click(primary);
  expect(screen.getByTestId("investigation-location")).toHaveTextContent(
    "/assistant?incidentId=incident&clusterUid=cluster&conversation=conversation-9&investigationJob=job-v3&investigationTurn=turn-9",
  );
  // The legacy result view is not entered and no job is started.
  expect(screen.getByTestId("investigation-location")).not.toHaveTextContent(
    "jobId=",
  );
  expect(api.job).not.toHaveBeenCalled();
  expect(api.create).not.toHaveBeenCalled();
});

// W4: a v2 job of the same incident keeps its own result view. The primary
// history entry opens the result of exactly that job.
it("keeps the legacy result view for a v2 history entry of the same incident", async () => {
  setNativeCredentials("tenant", "csrf");
  const reply = (data: unknown) =>
    Promise.resolve({ status: 200, data: { data, requestId: "test" } });
  api.history.mockImplementation(() =>
    reply([
      {
        jobId: "job-v2",
        schemaVersion: "investigation-job/v2",
        state: "succeeded",
        triggerRevision: 3,
      },
    ]),
  );
  api.create.mockClear();
  function Location() {
    const location = useLocation();
    return (
      <span data-testid="investigation-location">
        {location.pathname + location.search}
      </span>
    );
  }
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <MemoryRouter initialEntries={["/incident"]}>
        <Location />
        <InvestigationPanel
          incident={{ incidentId: "incident", revision: 1 } as IncidentV2}
          assistantHref="/assistant?incidentId=incident&clusterUid=cluster"
        />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  const primary = await screen.findByRole("button", { name: /故障版本 3/ });
  fireEvent.click(primary);
  expect(screen.getByTestId("investigation-location")).toHaveTextContent(
    "/incident?jobId=job-v2",
  );
  expect(screen.getByTestId("investigation-location")).not.toHaveTextContent(
    "conversation=",
  );
  expect(api.create).not.toHaveBeenCalled();
});
it("confirms cancellation of the frozen legacy job and sends nothing when dismissed", async () => {
  setNativeCredentials("tenant", "csrf");
  const reply = (data: unknown) =>
    Promise.resolve({ status: 200, data: { data, requestId: "test" } });
  api.history.mockImplementation(() => reply([]));
  api.steps.mockImplementation(() => reply([]));
  api.job.mockImplementation(() =>
    reply({
      jobId: "legacy-job",
      incidentId: "incident",
      subject: "user:reader",
      state: "running",
      triggerRevision: 1,
      budget: {},
      budgetConsumed: {},
      budgetReserved: {},
    }),
  );
  api.cancel.mockClear();
  api.cancel.mockImplementation(() => reply({ state: "cancel_requested" }));
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <MemoryRouter initialEntries={["/incident?jobId=legacy-job"]}>
        <InvestigationPanel
          incident={{ incidentId: "incident", revision: 1 } as IncidentV2}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "取消调查" })).toBeEnabled(),
  );
  fireEvent.click(screen.getByRole("button", { name: "取消调查" }));
  expect(api.cancel).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "继续运行" }));
  expect(api.cancel).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "取消调查" }));
  fireEvent.click(screen.getByRole("button", { name: "确认停止" }));
  await waitFor(() => expect(api.cancel).toHaveBeenCalledTimes(1));
  expect(api.cancel.mock.calls[0][0]).toBe("legacy-job");
  expect(api.cancel.mock.calls[0][2].headers["Idempotency-Key"]).toBeTruthy();
});

it("rejects a job returned for another incident before loading steps or enabling cancellation", async () => {
  setNativeCredentials("tenant", "csrf");
  const reply = (data: unknown) =>
    Promise.resolve({ status: 200, data: { data, requestId: "test" } });
  api.history.mockImplementation(() => reply([]));
  api.job.mockImplementation(() =>
    reply({
      jobId: "wrong-job",
      incidentId: "other",
      subject: "user:reader",
      state: "running",
      result: { summary: "other incident evidence" },
    }),
  );
  api.steps.mockClear();
  api.cancel.mockClear();
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <MemoryRouter initialEntries={["/incident?jobId=wrong-job"]}>
        <InvestigationPanel
          incident={{ incidentId: "incident", revision: 1 } as IncidentV2}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  await waitFor(() => expect(screen.getByRole("alert")).toBeInTheDocument());
  expect(screen.queryByText("other incident evidence")).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "取消调查" }),
  ).not.toBeInTheDocument();
  expect(api.steps).not.toHaveBeenCalled();
  expect(api.cancel).not.toHaveBeenCalled();
});
