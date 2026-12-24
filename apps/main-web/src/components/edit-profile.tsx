"use client";

// /settings/profile form (owner decision 2026-12-24, REQUIREMENT §4.4):
// own display name, bio, and profile picture. A chosen picture uploads
// immediately through the backend image pipeline (purpose=avatar) so the
// preview is the server-processed image; PATCH /api/v1/me/profile then
// attaches it on save. The backend re-validates
// everything and only ever edits the session user's own profile.

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  ApiError,
  apiRequest,
  fetchMe,
  formatCount,
  uploadMedia,
  type Me,
} from "@/lib/api";
import {
  AVATAR_ACCEPT,
  MAX_BIO_CHARS,
  MAX_DISPLAY_NAME_CHARS,
  buildProfilePatch,
  charCount,
  isEmptyPatch,
  validateAvatarFile,
  validateProfileForm,
  type ProfileFormValues,
} from "@/lib/profile";
import { Avatar } from "./avatar";
import { VerifiedBadge } from "./verified-badge";

export function EditProfile() {
  const router = useRouter();
  const [me, setMe] = useState<Me | null | undefined>(undefined);
  const [initial, setInitial] = useState<ProfileFormValues | null>(null);
  const [displayName, setDisplayName] = useState("");
  const [bio, setBio] = useState("");
  const [avatarMediaId, setAvatarMediaId] = useState<string | null>(null);
  const [previewUrl, setPreviewUrl] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const fileRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    let alive = true;
    fetchMe().then((who) => {
      if (!alive) return;
      if (!who) {
        router.replace("/login?next=/settings/profile");
        setMe(null);
        return;
      }
      setMe(who);
      const values: ProfileFormValues = {
        displayName: who.display_name ?? "",
        bio: who.bio ?? "",
        avatarMediaId: who.avatar_media_id ?? null,
      };
      setInitial(values);
      setDisplayName(values.displayName);
      setBio(values.bio);
      setAvatarMediaId(values.avatarMediaId);
    });
    return () => {
      alive = false;
    };
  }, [router]);

  if (me === undefined || (me && !initial)) return <p>লোড হচ্ছে…</p>;
  if (!me || !initial) {
    return (
      <p>
        Profile edit করতে আগে{" "}
        <Link href="/login?next=/settings/profile">login করুন</Link>।
      </p>
    );
  }

  const hasPicture = !!avatarMediaId;

  async function chooseFile(file: File | undefined) {
    if (!file || uploading) return;
    const problem = validateAvatarFile(file);
    if (problem) {
      setError(problem);
      return;
    }
    setError("");
    setNotice("");
    setUploading(true);
    try {
      const uploaded = await uploadMedia(file, "avatar");
      setAvatarMediaId(uploaded.id);
      setPreviewUrl(uploaded.thumbnail_url ?? uploaded.url);
      setNotice("ছবি তৈরি — সেভ করলে profile-এ বসবে।");
    } catch (err) {
      setError(
        err instanceof ApiError
          ? err.message
          : "ছবি আপলোড করা যায়নি। আবার চেষ্টা করুন।",
      );
    } finally {
      setUploading(false);
      if (fileRef.current) fileRef.current.value = "";
    }
  }

  function removePicture() {
    setPreviewUrl(null);
    setAvatarMediaId(null);
    setNotice("");
    if (fileRef.current) fileRef.current.value = "";
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!me || !initial || busy) return;
    const problem = validateProfileForm({ displayName, bio });
    if (problem) {
      setError(problem);
      return;
    }
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const patch = buildProfilePatch(initial, {
        displayName,
        bio,
        avatarMediaId,
      });
      if (isEmptyPatch(patch)) {
        setNotice("কোনো বদল হয়নি।");
        return;
      }
      await apiRequest("PATCH", "/api/v1/me/profile", { ...patch });
      router.push(`/@${me.username}`);
      router.refresh();
    } catch (err) {
      setError(
        err instanceof ApiError
          ? err.message
          : "Profile সেভ করা যায়নি। আবার চেষ্টা করুন।",
      );
    } finally {
      setBusy(false);
    }
  }

  return (
    <form className="box-pad edit-profile" onSubmit={submit}>
      {!me.email_verified ? (
        <p className="form-error">
          Profile edit করতে আগে email verify করুন। Verify করার পর আবার এই
          page-এ আসুন।
        </p>
      ) : null}
      {error ? <p className="form-error">{error}</p> : null}
      {notice ? <p className="form-success">{notice}</p> : null}

      <div className="edit-avatar-row">
        <Avatar
          name={displayName || me.display_name}
          size={84}
          src={previewUrl}
          mediaId={previewUrl ? null : avatarMediaId}
          username={!previewUrl && avatarMediaId ? me.username : null}
        />
        <div>
          <p className="edit-avatar-name">
            {displayName || me.display_name}
            <VerifiedBadge verified={me.is_verified} size={18} />
          </p>
          <p className="eng-note">@{me.username}</p>
          <div className="edit-avatar-actions">
            <label className="like-btn edit-avatar-upload">
              {uploading ? "আপলোড হচ্ছে…" : "ছবি বদলান"}
              <input
                ref={fileRef}
                type="file"
                accept={AVATAR_ACCEPT}
                aria-label="Profile ছবি বেছে নিন"
                disabled={busy || uploading || !me.email_verified}
                onChange={(e) => chooseFile(e.target.files?.[0])}
              />
            </label>
            {hasPicture ? (
              <button
                type="button"
                className="report-link"
                disabled={busy}
                onClick={removePicture}
              >
                ছবি সরান
              </button>
            ) : null}
          </div>
          <p className="eng-note">JPEG, PNG, WebP বা GIF — সর্বোচ্চ ১০ MB।</p>
        </div>
      </div>

      <div className="form-field">
        <label htmlFor="edit-display-name">নাম</label>
        <input
          id="edit-display-name"
          value={displayName}
          maxLength={MAX_DISPLAY_NAME_CHARS}
          disabled={busy || !me.email_verified}
          onChange={(e) => setDisplayName(e.target.value)}
          required
        />
        <p className="eng-note edit-char-count">
          {formatCount(charCount(displayName.trim()))} /{" "}
          {formatCount(MAX_DISPLAY_NAME_CHARS)}
        </p>
      </div>

      <div className="form-field">
        <label htmlFor="edit-bio">Bio</label>
        <textarea
          id="edit-bio"
          value={bio}
          maxLength={MAX_BIO_CHARS}
          disabled={busy || !me.email_verified}
          onChange={(e) => setBio(e.target.value)}
          placeholder="নিজের সম্পর্কে দুই-এক লাইন লিখুন…"
        />
        <p className="eng-note edit-char-count">
          {formatCount(charCount(bio.trim()))} / {formatCount(MAX_BIO_CHARS)}
        </p>
      </div>

      <div className="eng-row">
        <button
          type="submit"
          className="like-btn active"
          disabled={busy || uploading || !me.email_verified}
        >
          {busy ? "সেভ হচ্ছে…" : "সেভ করুন"}
        </button>
        <Link href={`/@${me.username}`} className="report-link">
          বাতিল
        </Link>
      </div>
    </form>
  );
}
