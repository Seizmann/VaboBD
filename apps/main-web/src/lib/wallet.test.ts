import { describe, expect, it } from "vitest";
import {
  PAYOUT_STATUS_LABELS,
  approxPoisha,
  formatPoisha,
  formatRate,
  formatVabna,
  hasOpenPayout,
  isValidBdMobile,
  minPayoutFor,
  payoutProgress,
  type PayoutRequest,
} from "./wallet";

describe("formatVabna", () => {
  it("uses Bangla digits and the ভাবনা unit", () => {
    expect(formatVabna(5000)).toBe("৫,০০০ ভাবনা");
    expect(formatVabna(0)).toBe("০ ভাবনা");
    expect(formatVabna(-50)).toContain("-");
    expect(formatVabna(-50)).toContain("৫০");
  });
});

describe("formatPoisha", () => {
  it("converts poisha to taka", () => {
    expect(formatPoisha(1000)).toBe("৳১০");
    expect(formatPoisha(50000)).toBe("৳৫০০");
    expect(formatPoisha(0)).toBe("৳০");
  });
  it("shows paisa only when non-zero, zero-padded", () => {
    expect(formatPoisha(1050)).toBe("৳১০.৫০");
    expect(formatPoisha(1005)).toBe("৳১০.০৫");
    expect(formatPoisha(99)).toBe("৳০.৯৯");
  });
  it("keeps the sign for negatives", () => {
    expect(formatPoisha(-1050)).toBe("-৳১০.৫০");
  });
});

describe("formatRate", () => {
  it("renders the starting rate", () => {
    expect(formatRate(1000)).toBe("১০০ ভাবনা = ৳১০");
  });
});

describe("approxPoisha", () => {
  it("floors like the backend", () => {
    expect(approxPoisha(100, 1000)).toBe(1000);
    expect(approxPoisha(5000, 1000)).toBe(50000);
    expect(approxPoisha(3, 333)).toBe(9);
    expect(approxPoisha(0, 1000)).toBe(0);
    expect(approxPoisha(100, 0)).toBe(0);
  });
});

describe("payoutProgress", () => {
  it("clamps to 0-100", () => {
    expect(payoutProgress(0, 5000)).toBe(0);
    expect(payoutProgress(2500, 5000)).toBe(50);
    expect(payoutProgress(5000, 5000)).toBe(100);
    expect(payoutProgress(9000, 5000)).toBe(100);
    expect(payoutProgress(100, 0)).toBe(100);
  });
});

describe("isValidBdMobile", () => {
  it("accepts Bangladeshi mobiles, ignoring spaces/hyphens", () => {
    expect(isValidBdMobile("017" + "0".repeat(8))).toBe(true);
    expect(isValidBdMobile("018-0000 0000")).toBe(true);
    expect(isValidBdMobile("019" + "0".repeat(8))).toBe(true);
  });
  it("rejects bad prefixes and lengths", () => {
    expect(isValidBdMobile("012" + "0".repeat(8))).toBe(false);
    expect(isValidBdMobile("017123")).toBe(false);
    expect(isValidBdMobile("+88017" + "0".repeat(8))).toBe(false);
    expect(isValidBdMobile("")).toBe(false);
  });
});

describe("minPayoutFor / hasOpenPayout / status labels", () => {
  const wallet = { min_payout_mobile_vabna: 5000, min_payout_bank_vabna: 10000 };
  it("uses mobile vs bank minimums", () => {
    expect(minPayoutFor(wallet, "bkash")).toBe(5000);
    expect(minPayoutFor(wallet, "nagad")).toBe(5000);
    expect(minPayoutFor(wallet, "bank")).toBe(10000);
  });
  it("detects an open payout", () => {
    const base = { id: "1" } as PayoutRequest;
    expect(hasOpenPayout([{ ...base, status: "pending" }])).toBe(true);
    expect(hasOpenPayout([{ ...base, status: "approved" }])).toBe(true);
    expect(hasOpenPayout([{ ...base, status: "paid" }])).toBe(false);
    expect(hasOpenPayout([])).toBe(false);
  });
  it("has Bangla labels for every status", () => {
    for (const status of ["pending", "approved", "paid", "rejected", "cancelled"]) {
      expect(PAYOUT_STATUS_LABELS[status]).toBeTruthy();
    }
  });
});
