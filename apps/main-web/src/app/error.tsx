"use client";

// Route error boundary: a render/data failure shows a recoverable
// message with retry instead of a blank page or the framework overlay.

import Link from "next/link";

export default function ErrorPage({
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  return (
    <main className="column page-main">
      <div className="empty-state" role="alert">
        <h1 className="page-title" style={{ marginTop: 0 }}>
          কিছু একটা ভুল হয়েছে
        </h1>
        <p>পেজটি লোড করা যায়নি। আবার চেষ্টা করুন, অথবা হোমে ফিরে যান।</p>
        <p style={{ marginTop: 18, display: "flex", gap: 12, justifyContent: "center", flexWrap: "wrap" }}>
          <button type="button" className="primary-btn" onClick={reset}>
            আবার চেষ্টা করুন
          </button>
          <Link href="/" className="like-btn">
            হোমে যান
          </Link>
        </p>
      </div>
    </main>
  );
}
