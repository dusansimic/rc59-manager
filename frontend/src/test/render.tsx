import { createRouterTransport, type ConnectRouter } from "@connectrpc/connect";
import { TransportProvider } from "@connectrpc/connect-query";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, type RenderOptions } from "@testing-library/react";
import type { ReactElement, ReactNode } from "react";
import { MemoryRouter } from "react-router";

/** Render with RPC (in-memory router transport), react-query and a memory router. */
export function renderWithProviders(
  ui: ReactElement,
  opts: {
    routes?: (router: ConnectRouter) => void;
    route?: string;
    options?: Omit<RenderOptions, "wrapper">;
  } = {},
) {
  const transport = createRouterTransport(opts.routes ?? (() => {}));
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <TransportProvider transport={transport}>
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={[opts.route ?? "/"]}>{children}</MemoryRouter>
      </QueryClientProvider>
    </TransportProvider>
  );
  return { queryClient, ...render(ui, { wrapper: Wrapper, ...opts.options }) };
}

/** Render with a memory router only. */
export function renderWithRouter(ui: ReactElement, route = "/") {
  return render(ui, {
    wrapper: ({ children }) => <MemoryRouter initialEntries={[route]}>{children}</MemoryRouter>,
  });
}
