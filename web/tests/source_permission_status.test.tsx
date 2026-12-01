import { render, screen } from "@testing-library/react";
import { describe, it, expect } from "vitest";
import { PermissionStatus } from "../src/features/sources/PermissionStatus";

describe("source permission receipts", () => {
  it("does not infer a pass without a receipt", () => {
    render(<PermissionStatus value={null} />);
    expect(screen.getByText("尚未读取权限回执")).toBeTruthy();
    expect(screen.queryByText("核心资源只读权限已核验")).toBeNull();
  });
  it("shows the revision and bounded receipt without implying continuous authorization", () => {
    render(
      <PermissionStatus
        value={{
          state: "passed",
          reason: "readonly_scope_verified",
          sourceRevision: 3,
          checkedAt: "2026-12-01T01:00:00Z",
          validUntil: "2026-12-01T01:05:00Z",
        }}
      />,
    );
    expect(screen.getByText("核心资源只读权限已核验")).toBeTruthy();
    expect(screen.getByText(/仅证明声明范围内/)).toBeTruthy();
    expect(screen.getByText(/修订 3/)).toBeTruthy();
    expect(screen.getByText(/回执有效至/)).toBeTruthy();
  });
  it.each([
    [
      "failed",
      "excess_permission",
      "只读权限核验未通过",
      "凭据具有超出只读边界的权限",
    ],
    ["unknown", "review_incomplete", "无法证明只读权限", "权限检查结果不完整"],
    ["pending", "not_checked", "当前修订待核验", "尚无当前修订的权限回执"],
    ["expired", "check_expired", "只读权限回执已过期", "需要重新核验当前凭据"],
    [
      "disabled",
      "registration_disabled",
      "来源或集群已停用",
      "来源或集群已停用",
    ],
  ])("keeps %s truthful", (state, reason, label, message) => {
    render(<PermissionStatus value={{ state, reason }} />);
    expect(screen.getAllByText(label).length).toBeGreaterThan(0);
    expect(screen.getAllByText(message).length).toBeGreaterThan(0);
    expect(screen.queryByText("核心资源只读权限已核验")).toBeNull();
  });
});
