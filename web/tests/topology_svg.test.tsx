import { expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import type { ResourceEntityV2, ResourceGraphV2 } from "../src/api/generated/models";
import { TopologySvg } from "../src/features/graph/TopologySvg";
import { resource } from "./fixtures";

it("retains every node, centers the actual root and draws only observed edges", () => {
  const nodes = Array.from({ length: 7 }, (_, index) => ({ ...resource, canonicalId: `node-${index}`, name: `resource-${index}` })) as ResourceEntityV2[];
  const edges = [{ from: nodes[2].canonicalId, to: nodes[6].canonicalId }] as ResourceGraphV2["edges"];
  const select = vi.fn();
  render(<TopologySvg nodes={nodes} edges={edges} rootId={nodes[3].canonicalId} select={select} />);
  const svg = screen.getByRole("img");
  expect(svg.querySelectorAll('g[role="button"]')).toHaveLength(7);
  expect(svg.querySelectorAll("path")).toHaveLength(1);
  const root = screen.getByRole("button", { name: "查看 resource-3" });
  expect(root.querySelector("rect")).toHaveAttribute("x", "312");
  expect(root.querySelector("rect")).toHaveAttribute("y", "141");
  fireEvent.keyDown(screen.getByRole("button", { name: "查看 resource-6" }), { key: "Enter" });
  expect(select).toHaveBeenCalledWith(nodes[6]);
});

it("does not invent links when the returned edge set is empty", () => {
  render(<TopologySvg nodes={[resource]} edges={[]} rootId={resource.canonicalId} select={() => {}} />);
  expect(screen.getByRole("img").querySelectorAll("path")).toHaveLength(0);
});
