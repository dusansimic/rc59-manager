import { createConnectTransport } from "@connectrpc/connect-web";

// JSON over fetch; the backend serves the API under /api (cookie auth).
export const transport = createConnectTransport({
  baseUrl: "/api",
  useBinaryFormat: false,
});
