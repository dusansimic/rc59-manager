import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { MarkKind } from "@/gen/rcm/v1/classrooms_pb";
import { ClassroomGrid, type GridHost, type ClassroomGridProps } from "./ClassroomGrid";

const hosts: GridHost[] = [
  { id: 1n, hostname: "pc-01", enabled: true, gridRow: 0, gridCol: 0 },
  { id: 2n, hostname: "pc-02", label: "Front", enabled: true, gridRow: 0, gridCol: 1 },
  { id: 3n, hostname: "pc-10", enabled: false, gridRow: 1, gridCol: 0 },
  { id: 4n, hostname: "pc-b", enabled: true },
  { id: 5n, hostname: "pc-a", enabled: true },
];

function setup(props: Partial<ClassroomGridProps> = {}) {
  return render(
    <ClassroomGrid
      rows={2}
      cols={2}
      hosts={hosts}
      marks={[{ row: 1, col: 1, kind: MarkKind.TEACHER, text: "Teacher" }]}
      {...props}
    />,
  );
}

describe("ClassroomGrid", () => {
  it("renders hosts, label and marks", () => {
    setup();
    for (const n of ["pc-01", "pc-02", "pc-10"]) expect(screen.getByText(n)).toBeInTheDocument();
    expect(screen.getByText("Front")).toBeInTheDocument();
    expect(screen.getByText("Teacher")).toBeInTheDocument();
  });

  it("shows unplaced hosts sorted naturally with a count", () => {
    setup();
    expect(screen.getByText("Unplaced hosts (2)")).toBeInTheDocument();
    const names = screen
      .getAllByRole("button")
      .map((b) => b.textContent)
      .filter((t) => t === "pc-a" || t === "pc-b");
    expect(names).toEqual(["pc-a", "pc-b"]);
  });

  it("hides unplaced hosts with showUnplaced false", () => {
    setup({ showUnplaced: false });
    expect(screen.queryByText(/Unplaced hosts/)).not.toBeInTheDocument();
    expect(screen.queryByText("pc-a")).not.toBeInTheDocument();
  });

  it("marks selected hosts with aria-pressed", () => {
    setup({ selected: new Set([2n]) });
    expect(screen.getByRole("button", { name: /pc-02/ })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: /pc-01/ })).toHaveAttribute("aria-pressed", "false");
  });

  it("calls onCellClick with the host and the event", async () => {
    const onCellClick = vi.fn();
    setup({ onCellClick });
    await userEvent.click(screen.getByRole("button", { name: /pc-01/ }));
    expect(onCellClick).toHaveBeenCalledTimes(1);
    expect(onCellClick.mock.calls[0]?.[0]).toBe(hosts[0]);
    await userEvent.click(screen.getByRole("button", { name: "pc-a" }));
    expect(onCellClick.mock.calls[1]?.[0]).toBe(hosts[4]);
  });

  it("passes modifier keys to onCellClick", () => {
    const onCellClick = vi.fn();
    setup({ onCellClick });
    fireEvent.click(screen.getByRole("button", { name: /pc-01/ }), { ctrlKey: true });
    expect(onCellClick.mock.calls[0]?.[1].ctrlKey).toBe(true);
  });

  it("makes headers buttons only when handlers are set", async () => {
    const onRowHeaderClick = vi.fn();
    const onColHeaderClick = vi.fn();
    const { unmount } = setup();
    expect(screen.queryByRole("button", { name: "1" })).not.toBeInTheDocument();
    unmount();
    setup({ onRowHeaderClick, onColHeaderClick });
    const ones = screen.getAllByRole("button", { name: "2" });
    expect(ones).toHaveLength(2);
    // Order: column headers come first, then row headers.
    await userEvent.click(ones[0]!);
    await userEvent.click(ones[1]!);
    expect(onColHeaderClick).toHaveBeenCalledWith(1);
    expect(onRowHeaderClick).toHaveBeenCalledWith(1);
  });

  it("shows job state overlay and progress", () => {
    const { container } = setup({
      jobStateMap: new Map([
        [1n, { state: "running", progress: 0.5 }],
        [2n, { state: "ok" }],
      ]),
    });
    expect(container.querySelector(".animate-spin")).toBeInTheDocument();
    expect(container.querySelector('[style*="width: 50%"]')).toBeInTheDocument();
  });

  it("renders a custom overlay for each host", () => {
    setup({ renderOverlay: (h) => <i data-testid="ov">{h.id.toString()}</i> });
    expect(screen.getAllByTestId("ov")).toHaveLength(hosts.length);
  });

  it("selects a rectangle with shift + drag", () => {
    const onRectSelect = vi.fn();
    setup({ onRectSelect });
    const a = screen.getByRole("button", { name: /pc-01/ });
    const b = screen.getByRole("button", { name: /pc-10/ });
    fireEvent.pointerDown(a, { shiftKey: true, button: 0, ctrlKey: true });
    fireEvent.pointerEnter(b);
    fireEvent.pointerUp(window);
    expect(onRectSelect).toHaveBeenCalledWith({ row: 0, col: 0 }, { row: 1, col: 0 }, true);
  });

  it("does not start a drag without shift", () => {
    const onRectSelect = vi.fn();
    setup({ onRectSelect });
    fireEvent.pointerDown(screen.getByRole("button", { name: /pc-01/ }), { button: 0 });
    fireEvent.pointerUp(window);
    expect(onRectSelect).not.toHaveBeenCalled();
  });

  it("renders empty cells without hosts inside the grid", () => {
    const { container } = setup({ hosts: [], marks: [] });
    expect(within(container).queryAllByRole("button")).toHaveLength(0);
    expect(container.querySelectorAll(".border-dashed")).toHaveLength(4);
  });
});
