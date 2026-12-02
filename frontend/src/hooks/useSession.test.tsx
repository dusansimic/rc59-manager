import { createRouterTransport } from "@connectrpc/connect";
import { TransportProvider } from "@connectrpc/connect-query";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it } from "vitest";
import { SessionService } from "@/gen/rcm/v1/session_pb";
import { useSessionState } from "./useSession";

describe("useSessionState", () => {
  it("maps accounts to unlock state and expiry", async () => {
    const transport = createRouterTransport(({ service }) => {
      service(SessionService, {
        getSessionState: () => ({
          sessions: [
            { accountId: 1n, unlocked: true, expiresAt: { seconds: 1_800_000_000n, nanos: 0 } },
            { accountId: 2n, unlocked: false },
          ],
        }),
      });
    });
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <TransportProvider transport={transport}>
        <QueryClientProvider client={qc}>{children}</QueryClientProvider>
      </TransportProvider>
    );
    const { result } = renderHook(() => useSessionState(), { wrapper });
    expect(result.current.byAccount.size).toBe(0);
    await waitFor(() => expect(result.current.byAccount.size).toBe(2));
    expect(result.current.byAccount.get(1n)).toEqual({
      unlocked: true,
      expiresAt: new Date(1_800_000_000_000),
    });
    expect(result.current.byAccount.get(2n)).toEqual({ unlocked: false, expiresAt: undefined });
  });
});
