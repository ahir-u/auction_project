export const paymentLimitCents = 1_000_000;

export function formatCents(cents, currency = "USD") {
  const value = BigInt(cents);
  const fraction = String(value % 100n).padStart(2, "0");
  return new Intl.NumberFormat("en-US", { style: "currency", currency })
    .formatToParts(value / 100n)
    .map((part) => part.type === "fraction" ? fraction : part.value)
    .join("");
}

export function centsInput(cents) {
  const value = BigInt(cents);
  return `${value / 100n}.${String(value % 100n).padStart(2, "0")}`;
}

export function parseTermCents(input) {
  const match = /^(\d{1,7})(?:\.(\d{1,2}))?$/.exec(input.trim());
  if (!match) return null;
  const cents = BigInt(match[1]) * 100n + BigInt((match[2] ?? "").padEnd(2, "0"));
  return cents >= 1n && cents <= 100_000_000n ? Number(cents) : null;
}

export function parseBidCents(input) {
  const match = /^(\d{1,5})(?:\.(\d{1,2}))?$/.exec(input.trim());
  if (!match) return null;
  const cents = BigInt(match[1]) * 100n + BigInt((match[2] ?? "").padEnd(2, "0"));
  return cents >= 1n && cents <= BigInt(paymentLimitCents) ? Number(cents) : null;
}
