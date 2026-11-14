export type PaymentReturnState = "none" | "confirming" | "confirmed";

export function paymentReturnState(
  requested: boolean,
  sessionId: string | null,
  purchases: readonly { provider_reference: string | null; status: string }[],
): PaymentReturnState {
  if (!requested || !sessionId) return "none";
  return purchases.some((purchase) => purchase.provider_reference === sessionId && purchase.status === "paid")
    ? "confirmed"
    : "confirming";
}