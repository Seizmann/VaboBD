import type { Metadata } from "next";
import { MyPosts } from "@/components/editor/my-posts";

export const metadata: Metadata = { title: "আমার পোস্ট", robots: { index: false } };

export default function MyPostsPage() {
  return (
    <main className="column page-main">
      <MyPosts />
    </main>
  );
}
