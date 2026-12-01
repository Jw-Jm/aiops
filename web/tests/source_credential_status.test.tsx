import { render, screen } from "@testing-library/react";
import { describe, it, expect } from "vitest";
import { CredentialStatus } from "../src/features/sources/CredentialStatus";

describe("source credential observations", () => {
  it("does not claim an effective credential without runtime proof", () => {
    render(<CredentialStatus value={null} credentialRevision={2} />);
    expect(screen.getByText("尚未读取凭据状态")).toBeTruthy();
    expect(screen.queryByText("运行凭据与登记引用一致")).toBeNull();
  });
  it("separates a recorded rotation from an effective credential", () => {
    render(
      <CredentialStatus
        value={{
          state: "pending",
          reason: "rotation_recorded_runtime_pending",
          sourceRevision: 5,
          credentialRevision: 1,
          observedAt: "2026-12-01T01:00:00Z",
        }}
        credentialRevision={2}
      />,
    );
    expect(screen.getByText("轮换已登记，运行材料待生效")).toBeTruthy();
    expect(screen.getByText(/运行端核对当前凭据材料前/)).toBeTruthy();
    expect(screen.getByText(/登记凭据修订 2/)).toBeTruthy();
    expect(screen.getByText(/运行生效修订 1/)).toBeTruthy();
    expect(screen.getByText(/新凭据尚未生效/)).toBeTruthy();
    expect(screen.queryByText("运行凭据与登记引用一致")).toBeNull();
  });
  it.each([
    [
      "effective",
      "credential_binding_matched",
      "运行凭据与登记引用一致",
      /凭据文件声明的引用与登记一致/,
    ],
    [
      "undeclared",
      "credential_binding_undeclared",
      "凭据文件未声明绑定",
      /旧版凭据文件未声明引用/,
    ],
    [
      "unavailable",
      "credential_file_unreadable",
      "运行凭据文件不可用",
      /采集器当前读不到凭据文件/,
    ],
    [
      "stale",
      "credential_observation_stale",
      "运行凭据证明已过期",
      /运行端最近未刷新材料证明/,
    ],
    [
      "disabled",
      "registration_disabled",
      "来源或集群已停用",
      /来源或集群已停用/,
    ],
    [
      "pending",
      "runtime_material_unobserved",
      "轮换已登记，运行材料待生效",
      /尚无运行端材料证明/,
    ],
  ])("keeps %s truthful", (state, reason, label, message) => {
    render(<CredentialStatus value={{ state, reason }} />);
    expect(screen.getAllByText(label).length).toBeGreaterThan(0);
    expect(screen.getAllByText(message).length).toBeGreaterThan(0);
  });
  it("shows the material digest prefix only, never the full material", () => {
    render(
      <CredentialStatus
        value={{
          state: "effective",
          reason: "credential_binding_matched",
          sourceRevision: 5,
          credentialRevision: 2,
          materialDigest: "sha256:1a2b3c4d",
          observedAt: "2026-12-01T01:00:00Z",
        }}
        credentialRevision={2}
      />,
    );
    expect(screen.getByText(/材料摘要 sha256:1a2b3c4d/)).toBeTruthy();
    expect(screen.queryByText(/新凭据尚未生效/)).toBeNull();
  });
});

it("does not call failed Kubernetes checks an effective credential", () => {
  render(
    <CredentialStatus
      credentialRevision={2}
      value={{
        state: "unavailable",
        reason: "readonly_check_unavailable",
        sourceRevision: 3,
        credentialRevision: 0,
      }}
    />,
  );
  expect(screen.getByText("运行凭据暂无有效核验证明")).toBeTruthy();
  expect(screen.queryByText("运行凭据与登记引用一致")).toBeNull();
});
