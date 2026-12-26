import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { WindowControls } from "./WindowControls";

describe("WindowControls", () => {
  it("renders minimise, maximise and close actions", () => {
    const onMinimise = vi.fn();
    const onToggleMaximise = vi.fn();
    const onClose = vi.fn();
    render(
      <WindowControls
        maximised={false}
        onMinimise={onMinimise}
        onToggleMaximise={onToggleMaximise}
        onClose={onClose}
      />,
    );

    expect(screen.getByRole("group", { name: "窗口控制" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "最小化窗口" }));
    fireEvent.click(screen.getByRole("button", { name: "最大化窗口" }));
    fireEvent.click(screen.getByRole("button", { name: "关闭窗口" }));

    expect(onMinimise).toHaveBeenCalledTimes(1);
    expect(onToggleMaximise).toHaveBeenCalledTimes(1);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("switches the maximise action to restore when maximised", () => {
    const { rerender } = render(
      <WindowControls
        maximised={false}
        onMinimise={vi.fn()}
        onToggleMaximise={vi.fn()}
        onClose={vi.fn()}
      />,
    );

    expect(screen.getByRole("button", { name: "最大化窗口" })).toBeInTheDocument();
    rerender(
      <WindowControls
        maximised
        onMinimise={vi.fn()}
        onToggleMaximise={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    expect(screen.getByRole("button", { name: "还原窗口" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "最大化窗口" })).not.toBeInTheDocument();
  });
});
