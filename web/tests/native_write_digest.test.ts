import { expect, it } from "vitest";
import { nativeWriteDigest } from "../src/auth/nativeWriteDigest";
it("matches the Go password-binding vector and separates session secrets", async () => {
  const body = {
    displayName: "Fixture",
    initialPassword: "fixture-password-only",
    loginName: "fixture",
  };
  const digest = await nativeWriteDigest(
    "fixture-csrf-key-0001",
    "POST",
    "/api/v1/admin/users",
    body,
  );
  expect(digest).toBe(
    "sha256:fc2b165f95a07f306fb21f5e74d14bcc50cfdb31f6b16429262f8e6f3dfae586",
  );
  expect(
    await nativeWriteDigest(
      "fixture-csrf-key-0002",
      "POST",
      "/api/v1/admin/users",
      body,
    ),
  ).not.toBe(digest);
  expect(
    await nativeWriteDigest(
      "fixture-csrf-key-0001",
      "POST",
      "/api/v1/admin/users",
      {
        loginName: body.loginName,
        initialPassword: body.initialPassword,
        displayName: body.displayName,
      },
    ),
  ).toBe(digest);
  await expect(
    nativeWriteDigest("", "POST", "/api/v1/admin/users", body),
  ).rejects.toThrow();
});

it("blinds source passwords and tokens using the same Go vector", async () => {
  const path =
    "/api/v1/admin/source-registrations/11111111-1111-4111-8111-111111111111/connection";
  const body = {
    expectedRevision: 1,
    endpoint: "https://source.example",
    caPem: "",
    mode: "basic",
    username: "reader",
    password: "fixture-password",
    token: "",
    leaseNamespace: "",
    leaseName: "",
    controllerEndpoint: "",
    domainId: "",
  };
  expect(
    await nativeWriteDigest("fixture-csrf-key-0001", "POST", path, body),
  ).toBe(
    "sha256:4c8c49046593c3c3ecb7024b4af1d5a5b6e8df720b62c453497f76298617f3f1",
  );
  expect(
    await nativeWriteDigest("fixture-csrf-key-0002", "POST", path, body),
  ).not.toBe(
    await nativeWriteDigest("fixture-csrf-key-0001", "POST", path, body),
  );
  await expect(nativeWriteDigest("", "POST", path, body)).rejects.toThrow();
  expect(body.password).toBe("fixture-password");
});
