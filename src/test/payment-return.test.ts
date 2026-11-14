import { describe, expect, it } from "vitest";
import { paymentReturnState } from "@/lib/payment-return";

describe("payment return evidence", () => {
  it("does not treat a URL flag as payment proof", () => {
    expect(paymentReturnState(true, "cs_return", [])).toBe("confirming");
  });
  it("confirms only the matching paid purchase", () => {
    expect(paymentReturnState(true, "cs_return", [{ provider_reference: "cs_other", status: "paid" }])).toBe("confirming");
    expect(paymentReturnState(true, "cs_return", [{ provider_reference: "cs_return", status: "pending" }])).toBe("confirming");
    expect(paymentReturnState(true, "cs_return", [{ provider_reference: "cs_return", status: "paid" }])).toBe("confirmed");
  });
});