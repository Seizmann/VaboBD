import type { Metadata } from "next";
import { Suspense } from "react";
import { WriteEditor } from "@/components/editor/write-editor";
import { EditorSkeleton } from "@/components/skeletons";

export const metadata: Metadata = { title: "লিখুন", robots: { index: false } };

// Animated block editor (roadmap step 8). Auth + autosave run client-side.
export default function WritePage() {
  return (
    <main className="column page-main">
      <Suspense fallback={<EditorSkeleton />}>
        <WriteEditor />
      </Suspense>
    </main>
  );
}
