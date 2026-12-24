import { describe, expect, it } from "vitest";
import {
  buildProfilePatch,
  charCount,
  isEmptyPatch,
  validateAvatarFile,
  validateProfileForm,
  MAX_AVATAR_BYTES,
  MAX_BIO_CHARS,
  MAX_DISPLAY_NAME_CHARS,
  type ProfileFormValues,
} from "./profile";

const initial: ProfileFormValues = {
  displayName: "সিজান",
  bio: "পুরনো bio",
  avatarMediaId: "media-1",
};

describe("validateProfileForm", () => {
  it("accepts a normal name and bio", () => {
    expect(validateProfileForm({ displayName: "সিজান", bio: "লিখি।" })).toBeNull();
    expect(validateProfileForm({ displayName: "সিজান", bio: "" })).toBeNull();
  });
  it("rejects a blank or over-long name (rune-counted)", () => {
    expect(validateProfileForm({ displayName: "   ", bio: "" })).toContain("নাম");
    expect(
      validateProfileForm({ displayName: "অ".repeat(MAX_DISPLAY_NAME_CHARS + 1), bio: "" }),
    ).toContain(String(MAX_DISPLAY_NAME_CHARS));
    expect(
      validateProfileForm({ displayName: "অ".repeat(MAX_DISPLAY_NAME_CHARS), bio: "" }),
    ).toBeNull();
  });
  it("rejects an over-long bio", () => {
    expect(
      validateProfileForm({ displayName: "সিজান", bio: "অ".repeat(MAX_BIO_CHARS + 1) }),
    ).toContain(String(MAX_BIO_CHARS));
    expect(
      validateProfileForm({ displayName: "সিজান", bio: "অ".repeat(MAX_BIO_CHARS) }),
    ).toBeNull();
  });
});

describe("validateAvatarFile", () => {
  it("accepts supported images up to 10 MB", () => {
    for (const type of ["image/jpeg", "image/png", "image/webp", "image/gif"]) {
      expect(validateAvatarFile({ type, size: MAX_AVATAR_BYTES })).toBeNull();
    }
  });
  it("rejects other types, empty and oversized files", () => {
    expect(validateAvatarFile({ type: "image/svg+xml", size: 100 })).toContain("JPEG");
    expect(validateAvatarFile({ type: "application/pdf", size: 100 })).toContain("JPEG");
    expect(validateAvatarFile({ type: "image/png", size: 0 })).not.toBeNull();
    expect(validateAvatarFile({ type: "image/png", size: MAX_AVATAR_BYTES + 1 })).toContain("১০ MB");
  });
});

describe("buildProfilePatch", () => {
  it("is empty when nothing changed (whitespace aside)", () => {
    const patch = buildProfilePatch(initial, {
      displayName: " সিজান ",
      bio: "পুরনো bio ",
      avatarMediaId: "media-1",
    });
    expect(isEmptyPatch(patch)).toBe(true);
  });
  it("sends only changed fields, trimmed", () => {
    expect(buildProfilePatch(initial, { ...initial, bio: " নতুন bio " })).toEqual({
      bio: "নতুন bio",
    });
    expect(buildProfilePatch(initial, { ...initial, displayName: "মোহাম্মদ সিজান" })).toEqual({
      display_name: "মোহাম্মদ সিজান",
    });
  });
  it("sends the new avatar id, and null when the picture is removed", () => {
    expect(buildProfilePatch(initial, { ...initial, avatarMediaId: "media-2" })).toEqual({
      avatar_media_id: "media-2",
    });
    expect(buildProfilePatch(initial, { ...initial, avatarMediaId: null })).toEqual({
      avatar_media_id: null,
    });
  });
});

describe("charCount", () => {
  it("counts runes, not UTF-16 units", () => {
    expect(charCount("অআ")).toBe(2);
    expect(charCount("a😀b")).toBe(3);
  });
});
