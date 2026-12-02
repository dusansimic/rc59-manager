import { createClient } from "@connectrpc/connect";
import { JobService } from "@/gen/rcm/v1/jobs_pb";
import { StatusService } from "@/gen/rcm/v1/status_pb";
import { transport } from "@/lib/transport";

// Direct clients for server streams (connect-query does not handle streams).
export const jobClient = createClient(JobService, transport);
export const statusClient = createClient(StatusService, transport);
