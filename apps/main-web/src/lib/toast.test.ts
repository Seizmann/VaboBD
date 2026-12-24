import { describe, expect, it } from "vitest";
import { MAX_TOASTS, dismissToast, pushToast } from "./toast";

describe("toast queue", () => {
  it("appends and caps at MAX_TOASTS, dropping the oldest", () => {
    let q = pushToast([], { id: 1, message: "a" });
    q = pushToast(q, { id: 2, message: "b" });
    q = pushToast(q, { id: 3, message: "c" });
    q = pushToast(q, { id: 4, message: "d" });
    expect(q).toHaveLength(MAX_TOASTS);
    expect(q.map((t) => t.message)).toEqual(["b", "c", "d"]);
  });

  it("ignores an exact duplicate of the newest toast", () => {
    const q = pushToast([{ id: 1, message: "saved" }], {
      id: 2,
      message: "saved",
    });
    expect(q).toHaveLength(1);
  });

  it("dismisses by id", () => {
    expect(
      dismissToast(
        [
          { id: 1, message: "a" },
          { id: 2, message: "b" },
        ],
        1,
      ),
    ).toEqual([{ id: 2, message: "b" }]);
  });
});
