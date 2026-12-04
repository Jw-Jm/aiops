import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { vi, it, expect, beforeEach } from "vitest";
import { ConfigProvider } from "antd";
import { IncidentStateActions } from "../src/components/IncidentStateActions";
import { transitionIncident } from "../src/api/generated/platform";
vi.mock("../src/api/generated/platform", () => ({
  transitionIncident: vi.fn(),
}));
vi.mock("../src/api/client", () => ({
  checked: async (p: Promise<unknown>) => p,
  requestOptions: (signal: AbortSignal) => ({ signal }),
}));
beforeEach(() => vi.clearAllMocks());
function view(
  state = "open",
  revision = 7,
  onChanged = vi.fn<() => void | Promise<void>>(),
) {
  const node = render(
    <ConfigProvider theme={{ token: { motion: false } }}>
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { mutations: { retry: false } } })
        }
      >
        <IncidentStateActions
          incidentId="incident"
          state={state}
          revision={revision}
          onChanged={onChanged}
        />
      </QueryClientProvider>
    </ConfigProvider>,
  );
  fireEvent.click(screen.getByRole("button", { name: "更新处理状态" }));
  return { ...node, onChanged };
}
it("validates reason locally and binds the selected transition to the read revision", async () => {
  vi.mocked(transitionIncident).mockResolvedValue({
    status: 200,
    data: {},
  } as never);
  const { onChanged } = view();
  fireEvent.click(screen.getByRole("button", { name: /保存状态/ }));
  expect(screen.getByRole("alert")).toHaveTextContent("填写处理说明");
  expect(transitionIncident).not.toHaveBeenCalled();
  fireEvent.change(screen.getByLabelText("处理说明"), {
    target: { value: "  确认真实 PVC 异常  " },
  });
  fireEvent.click(screen.getByRole("button", { name: /保存状态/ }));
  await waitFor(() => expect(onChanged).toHaveBeenCalledOnce());
  expect(transitionIncident).toHaveBeenLastCalledWith(
    "incident",
    {
      expectedRevision: 7,
      targetState: "acknowledged",
      reason: "确认真实 PVC 异常",
    },
    expect.objectContaining({ signal: expect.any(AbortSignal) }),
  );
});
it("only offers closure after recovery", () => {
  view("resolved", 9);
  expect(screen.getByLabelText("目标状态")).toHaveValue("closed");
  expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual([
    "关闭故障",
  ]);
});
it("aborts pending work on leaving the incident", async () => {
  vi.mocked(transitionIncident).mockImplementation(() => new Promise(() => {}));
  const { unmount } = view();
  fireEvent.change(screen.getByLabelText("目标状态"), {
    target: { value: "mitigating" },
  });
  fireEvent.change(screen.getByLabelText("处理说明"), {
    target: { value: "开始处置" },
  });
  fireEvent.click(screen.getByRole("button", { name: /保存状态/ }));
  await waitFor(() => expect(transitionIncident).toHaveBeenCalledOnce());
  expect(vi.mocked(transitionIncident).mock.calls[0][1]).toMatchObject({
    targetState: "mitigating",
  });
  const signal = vi.mocked(transitionIncident).mock.calls[0][2]?.signal;
  unmount();
  expect(signal?.aborted).toBe(true);
});
it("blocks repeated transitions until the current revision is refreshed", async () => {
  vi.mocked(transitionIncident).mockResolvedValue({
    status: 200,
    data: {},
  } as never);
  let release = () => {};
  const refreshed = new Promise<void>((resolve) => {
    release = resolve;
  });
  const onChanged = vi.fn(() => refreshed);
  view("open", 4, onChanged);
  fireEvent.change(screen.getByLabelText("处理说明"), {
    target: { value: "确认受理" },
  });
  fireEvent.click(screen.getByRole("button", { name: /保存状态/ }));
  await waitFor(() => expect(onChanged).toHaveBeenCalledOnce());
  expect(screen.getByRole("button", { name: /保存状态/ })).toBeDisabled();
  expect(screen.getByLabelText("处理说明")).toBeDisabled();
  release();
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});
