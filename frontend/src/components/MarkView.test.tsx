import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { MarkKind } from "@/gen/rcm/v1/classrooms_pb";
import { MarkView } from "./MarkView";

describe("MarkView", () => {
  it("shows the given text", () => {
    render(<MarkView kind={MarkKind.TEACHER} text="Desk A" />);
    expect(screen.getByText("Desk A")).toBeInTheDocument();
  });
  it("falls back to the default label", () => {
    render(<MarkView kind={MarkKind.DOOR} text="" />);
    expect(screen.getByText("Door")).toBeInTheDocument();
  });
  it("shows the text of a label", () => {
    render(<MarkView kind={MarkKind.LABEL} text="Front" />);
    expect(screen.getByText("Front")).toBeInTheDocument();
  });
  it("shows no text for an aisle", () => {
    const { container } = render(<MarkView kind={MarkKind.AISLE} text="ignored" />);
    expect(screen.queryByText("ignored")).not.toBeInTheDocument();
    expect(container.querySelector("span")).toHaveTextContent("");
  });
});
