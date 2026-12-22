import createClient from "openapi-fetch";

import type { paths } from "./flanker";

export function createFlankerRestClient(
  baseUrl = "",
  fetchImpl: typeof fetch = globalThis.fetch,
) {
  return createClient<paths>({ baseUrl, fetch: fetchImpl });
}

export type FlankerRestClient = ReturnType<typeof createFlankerRestClient>;
