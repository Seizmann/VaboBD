import type { Metadata } from "next";
import { BookmarksList } from "@/components/engagement";

export const metadata: Metadata = { title: "সংরক্ষিত পোস্ট", robots: { index: false } };

export default function BookmarksPage() {
  return (
    <main className="column page-main">
      <h1 className="page-title">সংরক্ষিত পোস্ট</h1>
      <BookmarksList />
    </main>
  );
}
