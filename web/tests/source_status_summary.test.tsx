import { expect, it } from "vitest";
import { render, screen, cleanup } from "@testing-library/react";
import { SourceStatusSummary } from "../src/features/sources/SourceStatusSummary";
it("keeps registration separate from missing or failed source evidence", () => {
  for (const [proof, label] of [
    [{ credential: { state: "unavailable" } }, "凭据材料不可用"],
    [{ permission: { state: "failed" } }, "只读权限未通过"],
    [{ collection: { state: "degraded" } }, "采集证明不完整"],
    [{}, "采集与准入待核验"],
  ] as const) {
    render(<SourceStatusSummary source={{ status: "active", ...proof }} />);
    expect(screen.getByText("已启用")).toBeInTheDocument();
    expect(screen.getByText(label)).toBeInTheDocument();
    expect(screen.queryByText("可用")).toBeNull();
    cleanup();
  }
});
it("does not keep an old observation claim when registration is disabled", () => {
  render(
    <SourceStatusSummary
      source={{ status: "disabled", collection: { state: "observing" } }}
    />,
  );
  expect(screen.getByText("已停用")).toBeInTheDocument();
  expect(screen.queryByText("核心资源正在观测")).toBeNull();
});

it("shows actual current core observation or query admission without inventing whole-source health", () => {
  for (const [proof, label] of [
    [
      {
        collection: { state: "observing" },
        permission: { state: "passed" },
        credential: { state: "effective" },
      },
      "核心资源正在观测",
    ],
    [
      {
        queryCapability: { state: "enabled", verification: "verified" },
        credential: { state: "effective" },
      },
      "只读查询已准入",
    ],
  ] as const) {
    render(<SourceStatusSummary source={{ status: "active", ...proof }} />);
    expect(screen.getByText(label)).toBeInTheDocument();
    expect(screen.queryByText("采集与准入待核验")).toBeNull();
    cleanup();
  }
});
