export class DeliveryWriter {
  constructor(private readonly messages: Map<string, string[]>) {}
  deliver(destination: string, body: string): void {
    if (!destination.trim() || !body.trim()) throw new Error("invalid test delivery");
    this.messages.set(destination, [...(this.messages.get(destination) ?? []), body]);
  }
}

export class DeliveryReader {
  constructor(private readonly messages: ReadonlyMap<string, readonly string[]>) {}
  read(destination: string): string | undefined {
    return this.messages.get(destination)?.at(-1);
  }
}

const TEST_ONLY_DELIVERY_PROVIDERS = new Set([
  "local",
  "fake",
  "test",
  "memory",
  "mock",
  "stub",
  "noop",
  "console",
  "dev",
]);

export function validateDeliveryConfig(environment: string, provider: string): void {
  const env = environment.trim().toLowerCase();
  const normalized = provider.trim().toLowerCase();
  if (!env || !normalized) throw new Error("invalid delivery configuration");
  if ((env === "production" || env === "prod") && TEST_ONLY_DELIVERY_PROVIDERS.has(normalized))
    throw new Error("fake delivery forbidden in production");
}
