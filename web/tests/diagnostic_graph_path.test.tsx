import { it, expect } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { GraphView } from "../src/features/graph/GraphView";
import { resource } from "./fixtures";
it("highlights only actual shortest-path edges and rejects disconnected nodes in the SVG", () => {
  const nodes = ["Alpha", "Beta", "Gamma"].map((name, index) => ({
    ...resource,
    name,
    canonicalId: resource.canonicalId + index,
  }));
  const edge = {
    from: nodes[0].canonicalId,
    to: nodes[1].canonicalId,
    kind: "scheduled_on",
    confidence: 1,
    observedAt: "2026-12-04T00:00:00Z",
    validFrom: "2026-12-04T00:00:00Z",
    ttl: 0,
    provenance: {
      sourceRegistrationId: "source",
      ruleVersion: "v1",
      observedAt: "2026-12-04T00:00:00Z",
    },
  };
  const graph = {
    schemaVersion: "resource-graph/v2",
    graphRevision: { ownerEpoch: 1, graphGeneration: 1 },
    nodes,
    edges: [edge],
    budgets: { maxDepth: 1 },
    freshness: "fresh",
    warnings: [],
    degradedSources: [],
  };
  render(
    <MemoryRouter>
      <GraphView
        value={graph}
        scopeKey="scope"
        rootCanonicalId={nodes[0].canonicalId}
      />
    </MemoryRouter>,
  );
  function select(label: string, name: string) {
    const input = screen.getByRole("combobox", { name: label });
    const node = nodes.find((node) => node.name === name)!;
    fireEvent.change(input, { target: { value: node.canonicalId } });
  }
  select("路径起点", "Alpha");
  select("路径终点", "Gamma");
  expect(screen.getByRole("button", { name: "高亮关系路径" })).toBeEnabled();
  fireEvent.click(screen.getByRole("button", { name: "高亮关系路径" }));
  expect(screen.getByRole("status")).toHaveTextContent("没有可达关系");
  expect(document.querySelector('svg path[stroke="#a56518"]')).toBeNull();
  select("路径终点", "Beta");
  expect(screen.getByRole("button", { name: "高亮关系路径" })).toBeEnabled();
  fireEvent.click(screen.getByRole("button", { name: "高亮关系路径" }));
  expect(screen.getByRole("status")).toHaveTextContent("已高亮");
  expect(document.querySelectorAll('svg path[stroke="#a56518"]')).toHaveLength(
    1,
  );
  expect(
    document.querySelectorAll('svg rect[style*="stroke-width: 4"]'),
  ).toHaveLength(2);
});
