import type { Metadata } from "next";
import { Suspense } from "react";
import { WriteEditor } from "@/components/editor/write-editor";

export const metadata: Metadata = { title: "লিখুন", robots: { index: false } };

// Animated block editor (roadmap step 8). Auth + autosave run client-side.
export default function WritePage() {
  return (
    <Suspense fallback={<p style={{ padding: 30 }}>লোড হচ্ছে…</p>}>
      <WriteEditor />
    </Suspense>
  );
}
