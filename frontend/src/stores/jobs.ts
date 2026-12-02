import { create } from "zustand";

interface JobsState {
  /** Job shown on the overlay of a classroom, keyed by classroom id (as string). */
  activeJob: Record<string, bigint | undefined>;
  setActiveJob: (classroomId: string, jobId: bigint | undefined) => void;
}

export const useJobsStore = create<JobsState>()((set) => ({
  activeJob: {},
  setActiveJob: (classroomId, jobId) =>
    set((s) => ({ activeJob: { ...s.activeJob, [classroomId]: jobId } })),
}));
