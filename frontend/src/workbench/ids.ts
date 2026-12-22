function fallbackRandom(): string {
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
}

export function createOpaqueId(prefix: string): string {
  const cryptoApi = globalThis.crypto;
  const raw = typeof cryptoApi?.randomUUID === "function" ? cryptoApi.randomUUID() : fallbackRandom();
  return `${prefix}_${raw.replaceAll("-", "")}`.slice(0, 128);
}

export function createRequestId(): string {
  return createOpaqueId("req");
}

export function createIdempotencyKey(): string {
  return createOpaqueId("idem");
}
