import { Cdp, type CdpOptions } from "./client";

export { Cdp } from "./client";
export type { CdpOptions } from "./client";

/** Create and start a CDP client. */
export function init(opts: CdpOptions): Cdp {
  return new Cdp(opts);
}
