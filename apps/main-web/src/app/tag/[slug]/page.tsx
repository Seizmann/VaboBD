import type { Metadata } from "next";
import { fetchPosts } from "@/lib/api";
import { PostList, Section } from "@/components/ui";
import { LoadMore } from "@/components/load-more";

type Props = { params: Promise<{ slug: string }> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { slug } = await params;
  return { title: `#${decodeURIComponent(slug)}`, alternates: { canonical: `/tag/${slug}` } };
}

export default async function TagPage({ params }: Props) {
  const { slug } = await params;
  const tag = decodeURIComponent(slug);
  const page = await fetchPosts({ tag, limit: 10 });
  return (
    <main className="column">
      <Section title={`#${tag}`}>
        <PostList items={page.posts} emptyText="এই tag-এ এখনো পোস্ট নেই।" />
        <LoadMore initialCursor={page.next_cursor} query={{ tag }} initialIds={page.posts.map((p) => p.id)} />
      </Section>
    </main>
  );
}
