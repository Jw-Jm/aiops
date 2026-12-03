import { describe, expect, it } from "vitest";
import { ApiError } from "../src/api/client";
import { errorMessage } from "../src/features/action/JobTemplates";

describe("job template client rules", () => {
  it("maps revision conflicts to an explicit refresh message", () => {
    expect(
      errorMessage(new ApiError(409, "CONFLICT", "expectedRevision changed")),
    ).toBe("模板版本已变化，请刷新后重试。");
  });
  it("maps denial and keeps server messages otherwise", () => {
    expect(errorMessage(new ApiError(403, "FORBIDDEN", "denied"))).toBe(
      "没有执行该操作的权限。",
    );
    expect(errorMessage(new ApiError(400, "INVALID_ARGUMENT", "bad input"))).toBe(
      "INVALID_ARGUMENT · bad input",
    );
    expect(errorMessage(new Error("boom"))).toBe("请求失败，请稍后重试");
  });
});
