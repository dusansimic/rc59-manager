import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { FormField } from "./FormField";

describe("FormField", () => {
  it("links the label to the control", () => {
    render(
      <FormField label="Name" htmlFor="n">
        <input id="n" />
      </FormField>,
    );
    expect(screen.getByLabelText("Name")).toBeInTheDocument();
  });

  it("shows the hint without errors", () => {
    render(
      <FormField label="Name" hint="Any text">
        <input />
      </FormField>,
    );
    expect(screen.getByText("Any text")).toBeInTheDocument();
  });

  it("shows string and object errors joined, and hides the hint", () => {
    render(
      <FormField label="Name" hint="Any text" errors={["Too short", { message: "Bad" }, null, 5]}>
        <input />
      </FormField>,
    );
    expect(screen.getByText("Too short, Bad")).toBeInTheDocument();
    expect(screen.queryByText("Any text")).not.toBeInTheDocument();
  });

  it("shows no error text for empty errors", () => {
    const { container } = render(
      <FormField label="Name" errors={[undefined]}>
        <input />
      </FormField>,
    );
    expect(container.querySelector(".text-destructive")).toBeNull();
  });
});
