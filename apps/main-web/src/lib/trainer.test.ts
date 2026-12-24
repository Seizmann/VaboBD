import { describe, expect, it } from "vitest";
import { isApprovedTrainer, parseTrainerApplication, trainerStatusLabel } from "./trainer";

describe("parseTrainerApplication", () => {
  it("reads the {application:{...}} wrapper", () => {
    const app = parseTrainerApplication({
      application: { status: "pending", message: "hi", created_at: "2026-12-24T00:00:00Z" },
    });
    expect(app?.status).toBe("pending");
    expect(app?.message).toBe("hi");
  });
  it("reads a bare application object", () => {
    expect(parseTrainerApplication({ status: "approved" })?.status).toBe("approved");
  });
  it("returns null for empty/junk shapes (404 body, null)", () => {
    expect(parseTrainerApplication(null)).toBeNull();
    expect(parseTrainerApplication({})).toBeNull();
    expect(parseTrainerApplication({ application: null })).toBeNull();
    expect(parseTrainerApplication({ error: { code: "not_found" } })).toBeNull();
  });
});

describe("trainer status helpers", () => {
  it("labels known statuses in Bangla", () => {
    expect(trainerStatusLabel("pending")).toContain("review");
    expect(trainerStatusLabel("weird")).toBe("weird");
  });
  it("only approved counts as Trainer", () => {
    expect(isApprovedTrainer("approved")).toBe(true);
    expect(isApprovedTrainer("pending")).toBe(false);
    expect(isApprovedTrainer(undefined)).toBe(false);
  });
});
