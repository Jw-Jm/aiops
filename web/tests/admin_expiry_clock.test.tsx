// Real AdminPage state and expiry behavior; API/verification issuance are fixtures.
import { Profiler } from "react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AdminPage } from "../src/pages/admin/AdminPage";

const fixture = vi.hoisted(() => ({
  authMode: "oidc",
  stepTtl: 2000,
  receiptTtl: 2000,
}));
vi.mock("../src/auth/AuthProvider", () => ({
  useAuth: () => ({ authMode: fixture.authMode }),
}));
vi.mock("../src/app/ClusterContext", () => ({
  useClusterScope: () => ({
    configClusterUid: "fixture-cluster",
    configCandidates: [],
    configGeneration: 1,
  }),
  useConfigDraft: () => {},
}));
vi.mock("../src/auth/StepUpControl", () => ({
  StepUpControl: ({ onReady }: { onReady: (expires: string) => void }) => (
    <button
      onClick={() =>
        onReady(new Date(Date.now() + fixture.stepTtl).toISOString())
      }
    >
      fixture grant step-up
    </button>
  ),
}));
vi.mock("../src/pages/admin/RegistryEditor", () => ({
  RegistryEditor: ({ ready }: { ready: boolean }) => (
    <button disabled={!ready}>fixture registry write</button>
  ),
}));
vi.mock("../src/pages/admin/PolicyImpactPreview", () => ({
  PolicyImpactPreview: ({
    stamp,
    onReviewed,
  }: {
    stamp: string;
    onReviewed: (receipt: { stamp: string; expiresAt: number }) => void;
  }) => (
    <button
      onClick={() =>
        onReviewed({ stamp, expiresAt: Date.now() + fixture.receiptTtl })
      }
    >
      fixture accept impact
    </button>
  ),
}));

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-12-03T02:00:00Z"));
  fixture.authMode = "oidc";
  fixture.stepTtl = 2000;
  fixture.receiptTtl = 2000;
});
afterEach(() => vi.useRealTimers());

async function renderPage() {
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, staleTime: Infinity, gcTime: Infinity },
    },
  });
  client.setQueryData(["admin", "policies", undefined, "fixture-cluster", 1], {
    data: [],
    meta: {},
  });
  const committed = vi.fn();
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <Profiler id="admin" onRender={committed}>
          <AdminPage section="policies" />
        </Profiler>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  await act(async () => {
    await vi.advanceTimersByTimeAsync(250);
  });
  committed.mockClear();
  return committed;
}

it("does not commit the native admin page every second when no expiry exists", async () => {
  fixture.authMode = "native";
  const committed = await renderPage();
  await act(async () => {
    await vi.advanceTimersByTimeAsync(3500);
  });
  expect(committed).not.toHaveBeenCalled();
});

it("invalidates an OIDC step-up when its actual deadline expires", async () => {
  await renderPage();
  const write = screen.getByRole("button", { name: "fixture registry write" });
  expect(write).toBeDisabled();
  fireEvent.click(
    screen.getByRole("button", { name: "fixture grant step-up" }),
  );
  expect(write).toBeEnabled();
  await act(async () => {
    await vi.advanceTimersByTimeAsync(2100);
  });
  expect(write).toBeDisabled();
});

it("invalidates the reviewed policy receipt while a longer step-up remains valid", async () => {
  fixture.stepTtl = 10_000;
  await renderPage();
  fireEvent.change(screen.getByLabelText("策略 draftId"), {
    target: { value: "draft-fixture" },
  });
  fireEvent.change(screen.getByLabelText("签名 key ID"), {
    target: { value: "fixture-signer" },
  });
  fireEvent.change(screen.getByLabelText("公开签名"), {
    target: { value: "fixture-public-signature" },
  });
  fireEvent.click(
    screen.getByRole("button", { name: "fixture grant step-up" }),
  );
  fireEvent.click(
    screen.getByRole("button", { name: "fixture accept impact" }),
  );
  const publish = screen.getByRole("button", { name: "发布已签名版本" });
  expect(publish).toBeEnabled();
  await act(async () => {
    await vi.advanceTimersByTimeAsync(2100);
  });
  expect(
    screen.getByRole("button", { name: "fixture registry write" }),
  ).toBeEnabled();
  expect(publish).toBeDisabled();
});
