import { createApiClient } from "@rehearsal/api-client";

export const api = createApiClient({
  baseUrl: window.location.origin,
  // Looked up on every call, so that tests can replace it.
  fetch: (request) => globalThis.fetch(request),
});
