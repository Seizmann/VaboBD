import { describe, expect, it } from "vitest";
import {
  approxPoisha,
  formatPoisha,
  formatRate,
  formatVabna,
  payoutProgress,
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
