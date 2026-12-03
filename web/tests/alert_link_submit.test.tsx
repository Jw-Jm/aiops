import { expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AlertLinkDialog } from "../src/features/collab/AlertLinkDialog";

vi.mock("../src/api/generated/platform", () => ({
  getIncidents: vi.fn(async () => ({ status: 200, headers: new Headers(), data: { data: [], meta: {} } })),
  getIncident: vi.fn(),
}));

it("submits the real dialog form from its footer and runs validation", async () => {
  render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}>
    <AlertLinkDialog open findingId="finding" currentIncidentId="incident" clusterUid="cluster" onClose={() => {}} />
  </QueryClientProvider>);
  const button = screen.getByRole("button", { name: "保存关联" }) as HTMLButtonElement;
  expect(button.form).not.toBeNull();
  fireEvent.click(button);
  expect(await screen.findByText("请核对目标与关联原因并确认。")).toBeInTheDocument();
});
