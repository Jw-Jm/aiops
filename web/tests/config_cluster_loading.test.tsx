import { render, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  ClusterScopeProvider,
  useClusterScope,
} from "../src/app/ClusterContext";
const cluster = {
  clusterId: "id-east",
  clusterUid: "prod-east",
  displayName: "华东生产集群",
};
function ReadScope() {
  const s = useClusterScope();
  return (
    <div data-testid="scope">
      {s.configClusterUid || "none"}:{String(s.configInvalid)}
    </div>
  );
}
function harness(client: QueryClient, loading: boolean, allowed: boolean) {
  return (
    <QueryClientProvider client={client}>
      <MemoryRouter
        initialEntries={[
          "/access/sources?clusterUid=prod-east&configClusterUid=prod-east",
        ]}
      >
        <ClusterScopeProvider
          clusters={[cluster]}
          configCandidates={allowed ? [{ ...cluster }] : []}
          configLoading={loading}
        >
          <ReadScope />
        </ClusterScopeProvider>
      </MemoryRouter>
    </QueryClientProvider>
  );
}
it("waits for the configuration catalog without clearing its pending query or revoking a held selection", async () => {
  const client = new QueryClient();
  const remove = vi.spyOn(client, "removeQueries");
  const view = render(harness(client, true, false));
  expect(remove).not.toHaveBeenCalled();
  view.rerender(harness(client, false, true));
  await waitFor(() =>
    expect(screen.getByTestId("scope")).toHaveTextContent("prod-east:false"),
  );
  remove.mockClear();
  view.rerender(harness(client, true, false));
  expect(screen.getByTestId("scope")).toHaveTextContent("prod-east:false");
  expect(remove).not.toHaveBeenCalled();
  view.rerender(harness(client, false, true));
  expect(screen.getByTestId("scope")).toHaveTextContent("prod-east:false");
});
it("revokes once after a completed catalog removes the held UID, then remains stable across new empty arrays", async () => {
  const client = new QueryClient();
  const remove = vi.spyOn(client, "removeQueries");
  const view = render(harness(client, false, true));
  expect(screen.getByTestId("scope")).toHaveTextContent("prod-east:false");
  view.rerender(harness(client, false, false));
  await waitFor(() =>
    expect(screen.getByTestId("scope")).toHaveTextContent("none:true"),
  );
  const calls = remove.mock.calls.length;
  expect(calls).toBeGreaterThan(0);
  view.rerender(harness(client, false, false));
  view.rerender(harness(client, false, false));
  expect(remove).toHaveBeenCalledTimes(calls);
});
