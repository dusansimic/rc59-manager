import { useQueryClient } from "@tanstack/react-query";

/** Returns a function that refetches every active query. The data set is small, so this is simple and safe. */
export function useInvalidateAll() {
  const qc = useQueryClient();
  return () => qc.invalidateQueries();
}
