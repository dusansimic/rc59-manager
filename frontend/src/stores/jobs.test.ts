import { beforeEach, describe, expect, it } from "vitest";
import { useJobsStore } from "./jobs";

beforeEach(() => useJobsStore.setState({ activeJob: {} }));

describe("useJobsStore", () => {
  it("stores the active job per classroom", () => {
    useJobsStore.getState().setActiveJob("1", 10n);
    useJobsStore.getState().setActiveJob("2", 20n);
    expect(useJobsStore.getState().activeJob).toEqual({ "1": 10n, "2": 20n });
  });

  it("clears the job with undefined", () => {
    useJobsStore.getState().setActiveJob("1", 10n);
    useJobsStore.getState().setActiveJob("1", undefined);
    expect(useJobsStore.getState().activeJob["1"]).toBeUndefined();
  });
});
