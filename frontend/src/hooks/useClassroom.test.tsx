import { Code, ConnectError } from "@connectrpc/connect";
import { createRouterTransport } from "@connectrpc/connect";
import { TransportProvider } from "@connectrpc/connect-query";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it } from "vitest";
import { ClassroomService } from "@/gen/rcm/v1/classrooms_pb";
import { useClassroom } from "./useClassroom";

function wrapperFor(handler: (id: bigint) => { name: string }) {
  const transport = createRouterTransport(({ service }) => {
    service(ClassroomService, {
      getClassroom: (req) => {
        if (req.id === 404n) throw new ConnectError("nope", Code.NotFound);
        return { classroom: { id: req.id, ...handler(req.id) } };
      },
    });
  });
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: ReactNode }) => (
    <TransportProvider transport={transport}>
      <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    </TransportProvider>
  );
}

describe("useClassroom", () => {
  it("loads the classroom for a valid id", async () => {
    const { result } = renderHook(() => useClassroom("5"), {
      wrapper: wrapperFor(() => ({ name: "Lab 5" })),
    });
    expect(result.current.classroomId).toBe(5n);
    await waitFor(() => expect(result.current.classroom?.name).toBe("Lab 5"));
  });

  it("does not query for a missing id", () => {
    const { result } = renderHook(() => useClassroom(undefined), {
      wrapper: wrapperFor(() => ({ name: "x" })),
    });
    expect(result.current.classroomId).toBeUndefined();
    expect(result.current.fetchStatus).toBe("idle");
  });

  it("does not query for an id that is not a number", () => {
    const { result } = renderHook(() => useClassroom("abc"), {
      wrapper: wrapperFor(() => ({ name: "x" })),
    });
    expect(result.current.classroomId).toBeUndefined();
    expect(result.current.classroom).toBeUndefined();
    expect(result.current.fetchStatus).toBe("idle");
  });

  it("reports an error from the server", async () => {
    const { result } = renderHook(() => useClassroom("404"), {
      wrapper: wrapperFor(() => ({ name: "x" })),
    });
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(result.current.classroom).toBeUndefined();
  });
});
