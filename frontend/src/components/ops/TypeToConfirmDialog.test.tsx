import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { TypeToConfirmDialog } from "./TypeToConfirmDialog";

function setup(open = true) {
  const onConfirm = vi.fn();
  const onOpenChange = vi.fn();
  render(
    <TypeToConfirmDialog
      open={open}
      onOpenChange={onOpenChange}
      title="Clean hosts"
      description="Deletes files."
      phrase="Lab 1"
      confirmLabel="Clean"
      onConfirm={onConfirm}
    />,
  );
  return { onConfirm, onOpenChange };
}

describe("TypeToConfirmDialog", () => {
  it("disables confirm until the phrase matches", async () => {
    setup();
    const btn = screen.getByRole("button", { name: "Clean" });
    expect(btn).toBeDisabled();
    const input = screen.getByRole("textbox");
    await userEvent.type(input, "Lab");
    expect(btn).toBeDisabled();
    await userEvent.type(input, " 1");
    expect(btn).toBeEnabled();
  });

  it("is case sensitive", async () => {
    setup();
    await userEvent.type(screen.getByRole("textbox"), "lab 1");
    expect(screen.getByRole("button", { name: "Clean" })).toBeDisabled();
  });

  it("confirms and closes", async () => {
    const { onConfirm, onOpenChange } = setup();
    await userEvent.type(screen.getByRole("textbox"), "Lab 1");
    await userEvent.click(screen.getByRole("button", { name: "Clean" }));
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("confirms with Enter when the phrase matches", async () => {
    const { onConfirm } = setup();
    await userEvent.type(screen.getByRole("textbox"), "Lab 1{Enter}");
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  it("does not confirm with Enter on a wrong phrase", async () => {
    const { onConfirm } = setup();
    await userEvent.type(screen.getByRole("textbox"), "nope{Enter}");
    expect(onConfirm).not.toHaveBeenCalled();
  });

  it("cancel closes without confirm", async () => {
    const { onConfirm, onOpenChange } = setup();
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onConfirm).not.toHaveBeenCalled();
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("renders nothing when closed", () => {
    setup(false);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });
});
