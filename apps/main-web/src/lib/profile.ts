// Own-profile editing (owner decision 2026-12-24, REQUIREMENT §4.4).
// Pure helpers for the /settings/profile form; the backend
// (PATCH /api/v1/me/profile) re-validates everything server-side.

export const MAX_DISPLAY_NAME_CHARS = 80;
export const MAX_BIO_CHARS = 280;
export const MAX_AVATAR_BYTES = 10 * 1024 * 1024; // backend media cap (§8.2)

export const AVATAR_ACCEPT = "image/jpeg,image/png,image/webp,image/gif";
const AVATAR_TYPES = new Set(AVATAR_ACCEPT.split(","));

/** Rune count, so Bangla text is measured like the backend measures it. */
export function charCount(s: string): number {
  return [...s].length;
}

export interface ProfileFormValues {
  displayName: string;
  bio: string;
  avatarMediaId: string | null;
}

/** Bangla validation error for the text fields, or null when valid. */
export function validateProfileForm(values: {
  displayName: string;
  bio: string;
}): string | null {
  const name = values.displayName.trim();
  if (!name) return "নাম দিন।";
  if (charCount(name) > MAX_DISPLAY_NAME_CHARS) {
    return `নাম সর্বোচ্চ ${MAX_DISPLAY_NAME_CHARS} অক্ষরের হতে পারবে।`;
  }
  if (charCount(values.bio.trim()) > MAX_BIO_CHARS) {
    return `Bio সর্বোচ্চ ${MAX_BIO_CHARS} অক্ষরের হতে পারবে।`;
  }
  return null;
}

/** Bangla validation error for a chosen avatar file, or null when valid. */
export function validateAvatarFile(file: { type: string; size: number }): string | null {
  if (!AVATAR_TYPES.has(file.type)) {
    return "শুধু JPEG, PNG, WebP বা GIF ছবি দেওয়া যাবে।";
  }
  if (file.size <= 0) return "ছবিটা পড়া যাচ্ছে না। অন্য ছবি দিন।";
  if (file.size > MAX_AVATAR_BYTES) return "ছবি ১০ MB-এর বেশি হতে পারবে না।";
  return null;
}

export interface ProfilePatch {
  display_name?: string;
  bio?: string;
  avatar_media_id?: string | null;
}

/**
 * Diff the form against the loaded profile so PATCH only sends what
 * changed. avatar_media_id: null means "remove the picture"; an absent
 * key leaves it alone (backend absent-vs-null semantics).
 */
export function buildProfilePatch(
  initial: ProfileFormValues,
  current: ProfileFormValues,
): ProfilePatch {
  const patch: ProfilePatch = {};
  const name = current.displayName.trim();
  if (name !== initial.displayName.trim()) patch.display_name = name;
  const bio = current.bio.trim();
  if (bio !== initial.bio.trim()) patch.bio = bio;
  if (current.avatarMediaId !== initial.avatarMediaId) {
    patch.avatar_media_id = current.avatarMediaId;
  }
  return patch;
}

export function isEmptyPatch(patch: ProfilePatch): boolean {
  return Object.keys(patch).length === 0;
}
