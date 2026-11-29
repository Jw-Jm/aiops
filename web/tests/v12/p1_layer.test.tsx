import { expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { LayerProvider, V12Drawer, V12Modal } from "../../src/components/v12/Layer";

function Layers({ onBottom, onTop }: { onBottom: () => void; onTop: () => void }) {
  return (
    <>
      <V12Modal open title="底层抽屉" onClose={onBottom}>底层内容</V12Modal>
      <V12Modal open title="顶层确认" onClose={onTop}>顶层内容</V12Modal>
    </>
  );
}

function FocusLayer() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        onClick={(event) => {
          event.currentTarget.focus();
          setOpen(true);
        }}
      >
        open layer
      </button>
      <V12Modal open={open} title="焦点层" onClose={() => setOpen(false)}>
        <button onClick={() => setOpen(false)}>close layer</button>
      </V12Modal>
    </>
  );
}

it("closes only the top nested layer on Escape", async () => {
  const onBottom = vi.fn();
  const onTop = vi.fn();
  render(
    <LayerProvider>
      <Layers onBottom={onBottom} onTop={onTop} />
    </LayerProvider>,
  );
  expect(await screen.findByText("顶层内容")).toBeInTheDocument();
  fireEvent.keyDown(window, { key: "Escape" });
  expect(onTop).toHaveBeenCalledTimes(1);
  expect(onBottom).not.toHaveBeenCalled();
});

it("renders the portal skin and keeps a long drawer footer reachable", () => {
  render(
    <LayerProvider>
      <V12Drawer
        open
        title="长内容"
        onClose={() => {}}
        footer={<button>底部操作</button>}
      >
        <div>{"长内容 ".repeat(10)}</div>
      </V12Drawer>
    </LayerProvider>,
  );
  expect(document.querySelector(".v12-layer-root")).not.toBeNull();
  expect(screen.getByText("底部操作")).toBeInTheDocument();
});

it("ignores Escape while modal closing is disabled and allows it afterward", () => {
  const onClose = vi.fn();
  const view = (closeDisabled: boolean) => (
    <LayerProvider>
      <V12Modal open title="正在测试" closeDisabled={closeDisabled} onClose={onClose}>
        测试内容
      </V12Modal>
    </LayerProvider>
  );
  const { rerender } = render(view(true));
  fireEvent.keyDown(window, { key: "Escape" });
  expect(onClose).not.toHaveBeenCalled();
  rerender(view(false));
  fireEvent.keyDown(window, { key: "Escape" });
  expect(onClose).toHaveBeenCalledTimes(1);
});

it("gives a new dialog the same initial focus as the prototype native dialog", async () => {
  render(
    <LayerProvider>
      <V12Modal open title="我的账号" onClose={() => {}}>
        <p>账号信息</p>
      </V12Modal>
    </LayerProvider>,
  );
  // The production shell renders antd in zh-CN ("关闭"); the unit harness keeps
  // the library default, so both names are accepted here.
  const close = await screen.findByRole("button", { name: /关闭|Close/ });
  await waitFor(() => expect(document.activeElement).toBe(close));
});

it("keeps an explicit data-autofocus control ahead of the close button", async () => {
  render(
    <LayerProvider>
      <V12Modal open title="确认退出" onClose={() => {}}>
        <button data-autofocus>确认</button>
      </V12Modal>
    </LayerProvider>,
  );
  const confirm = await screen.findByText("确认");
  await waitFor(() => expect(document.activeElement).toBe(confirm));
});

it("restores focus to the trigger after a real portal layer closes", async () => {
  render(
    <LayerProvider>
      <FocusLayer />
    </LayerProvider>,
  );
  const trigger = screen.getByText("open layer");
  fireEvent.click(trigger);
  const close = await screen.findByText("close layer");
  fireEvent.click(close);
  await waitFor(() => expect(document.activeElement).toBe(trigger));
});
