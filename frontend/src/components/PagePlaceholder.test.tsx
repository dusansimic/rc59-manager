import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { NotFound } from "@/routes/NotFound";
import { renderWithRouter } from "@/test/render";
import { PagePlaceholder } from "./PagePlaceholder";

describe("PagePlaceholder", () => {
  it("shows the title and default text", () => {
    render(<PagePlaceholder title="Settings" />);
    expect(screen.getByRole("heading", { name: "Settings" })).toBeInTheDocument();
    expect(screen.getByText("Not implemented yet.")).toBeInTheDocument();
  });
  it("shows children instead of the default text", () => {
    render(
      <PagePlaceholder title="T">
        <p>Custom</p>
      </PagePlaceholder>,
    );
    expect(screen.getByText("Custom")).toBeInTheDocument();
    expect(screen.queryByText("Not implemented yet.")).not.toBeInTheDocument();
  });
});

describe("NotFound", () => {
  it("links to the classrooms", () => {
    renderWithRouter(<NotFound />);
    expect(screen.getByRole("heading", { name: "Page not found" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Go to classrooms" })).toHaveAttribute(
      "href",
      "/classrooms",
    );
  });
});
