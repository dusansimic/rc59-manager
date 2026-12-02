import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { JobHostState, JobKind, JobStatus } from "@/gen/rcm/v1/jobs_pb";
import { ErrorText, HostStateBadge, JobStatusBadge, KindBadge, kindLabels } from "./JobBadges";

describe("JobBadges", () => {
  it.each([
    [JobKind.PUSH, "Push"],
    [JobKind.COLLECT, "Collect"],
    [JobKind.EXEC, "Run"],
    [JobKind.CLEAN, "Clean"],
    [JobKind.VERIFY, "Verify"],
  ])("KindBadge %s", (kind, label) => {
    render(<KindBadge kind={kind} />);
    expect(screen.getByText(label)).toBeInTheDocument();
    expect(kindLabels[kind]).toBe(label);
  });

  it.each([
    [JobStatus.RUNNING, "Running"],
    [JobStatus.DONE, "Done"],
    [JobStatus.FAILED, "Failed"],
    [JobStatus.CANCELLED, "Cancelled"],
  ])("JobStatusBadge %s", (status, label) => {
    render(<JobStatusBadge status={status} />);
    expect(screen.getByText(label)).toBeInTheDocument();
  });

  it.each([
    [JobHostState.PENDING, "Queued"],
    [JobHostState.RUNNING, "Running"],
    [JobHostState.OK, "OK"],
    [JobHostState.FAILED, "Failed"],
    [JobHostState.SKIPPED, "Skipped"],
    [JobHostState.CANCELLED, "Cancelled"],
  ])("HostStateBadge %s", (state, label) => {
    render(<HostStateBadge state={state} />);
    expect(screen.getByText(label)).toBeInTheDocument();
  });

  it("ErrorText shows the label with a hint as title", () => {
    render(<ErrorText code="TIMEOUT" />);
    expect(screen.getByText("Timeout")).toHaveAttribute(
      "title",
      "The host did not finish in time.",
    );
  });

  it("ErrorText shows an unknown code as it is", () => {
    render(<ErrorText code="WEIRD" />);
    expect(screen.getByText("WEIRD")).toBeInTheDocument();
  });

  it("ErrorText renders nothing for an empty code", () => {
    const { container } = render(<ErrorText code="" />);
    expect(container).toBeEmptyDOMElement();
  });
});
