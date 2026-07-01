import { createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";

import { AdminService } from "@/gen/cdp/admin/v1/admin_pb";

// Same-origin base URL; Next.js rewrites proxy the RPC path to the control-plane.
const transport = createConnectTransport({ baseUrl: "/" });

export const adminClient = createClient(AdminService, transport);
