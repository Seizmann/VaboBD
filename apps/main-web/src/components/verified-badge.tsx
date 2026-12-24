// Green verified badge (owner decision 2026-12-24, REQUIREMENT §4.1):
// staff-selected accounts carry it next to their name. Recognition only —
// it grants no privilege, and it is not email verification.

export function VerifiedBadge({
  verified,
  size = 16,
}: {
  verified?: boolean | null;
  size?: number;
}) {
  if (!verified) return null;
  return (
    <span
      className="verified-badge"
      role="img"
      aria-label="Verified account"
      title="Verified account"
    >
      <svg
        width={size}
        height={size}
        viewBox="0 0 24 24"
        aria-hidden="true"
        focusable="false"
      >
        <circle cx="12" cy="12" r="10" fill="#1d9e57" />
        <path
          d="M8.2 12.6l2.5 2.5 5.1-5.6"
          fill="none"
          stroke="#fff"
          strokeWidth="2.4"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </svg>
    </span>
  );
}
