import type { Metadata } from "next";
import Link from "next/link";
import { StubPage } from "@/components/ui";

export const metadata: Metadata = { title: "লিখুন" };

// Animated block editor is roadmap step 8.
export default function WritePage() {
  return (
    <StubPage title="লিখুন">
      <p>
        Animated block editor শীঘ্রই আসছে — code না লিখেই রঙিন, সাজানো পোস্ট
        বানাতে পারবেন, live preview-সহ।
      </p>
      <p>
        ততদিন <Link href="/register">account খুলে</Link> রাখুন আর{" "}
        <Link href="/">হোমে</Link> অন্যের লেখা পড়ুন।
      </p>
    </StubPage>
  );
}
