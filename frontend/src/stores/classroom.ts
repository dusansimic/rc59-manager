import { create } from "zustand";
import { persist } from "zustand/middleware";
import type { Selection } from "@/lib/selection";

interface ClassroomState {
  /** Last opened classroom, used by the / redirect. */
  lastClassroomId: string | null;
  setLastClassroomId: (id: string | null) => void;
  /** Selected host ids, keyed by classroom id (as string). */
  selection: Record<string, Selection>;
  setSelection: (classroomId: string, sel: Selection) => void;
}

export const useClassroomStore = create<ClassroomState>()(
  persist(
    (set) => ({
      lastClassroomId: null,
      setLastClassroomId: (id) => set({ lastClassroomId: id }),
      selection: {},
      setSelection: (classroomId, sel) =>
        set((s) => ({ selection: { ...s.selection, [classroomId]: sel } })),
    }),
    {
      name: "rcm-classroom",
      // The selection is not stored on disk, only the last classroom.
      partialize: (s) => ({ lastClassroomId: s.lastClassroomId }),
    },
  ),
);
