import { render, screen } from "@testing-library/react";
import { describe, it, expect } from "vitest";
import { CollectionStatus } from "../src/features/sources/CollectionStatus";

describe("source collection proof", () => {
  it("does not infer collection from an enabled registration", () => {
    render(<CollectionStatus value={null} />);
    expect(screen.getByText("尚未读取采集证明")).toBeTruthy();
    expect(screen.queryByText("核心资源正在观测")).toBeNull();
  });
  it("binds the visible result to revision, kind coverage and check time", () => {
    render(<CollectionStatus value={{state:"observing",sourceRevision:4,healthyKinds:17,requiredKinds:17,checkedAt:"2026-12-01T01:00:00Z"}} />);
    expect(screen.getByText("核心资源正在观测")).toBeTruthy();
    expect(screen.getByText(/修订 4 · 核心资源类型 17\/17/)).toBeTruthy();
    expect(screen.getByText(/核对于/)).toBeTruthy();
  });
  it.each([["pending","当前修订待采集"],["degraded","核心采集证明不完整"],["incompatible","范围声明与采集器不兼容"],["disabled","来源或集群已停用"]])("keeps %s distinct", (state,label) => {
    render(<CollectionStatus value={{state}} />);
    expect(screen.getByText(label)).toBeTruthy();
  });
});
