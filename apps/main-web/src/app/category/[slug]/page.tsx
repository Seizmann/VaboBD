import type { Metadata } from "next";
import { fetchCategories, fetchPosts } from "@/lib/api";
import { PostList, Section } from "@/components/ui";
import { LoadMore } from "@/components/load-more";

type Props = { params: Promise<{ slug: string }> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { slug } = await params;
  const cat = (await fetchCategories()).find((c) => c.slug === slug);
  return { title: cat?.name ?? "ক্যাটাগরি", alternates: { canonical: `/category/${slug}` } };
}

export default async function CategoryPage({ params }: Props) {
  const { slug } = await params;
  const [categories, page] = await Promise.all([
    fetchCategories(),
    fetchPosts({ category: slug, limit: 10 }),
  ]);
  const cat = categories.find((c) => c.slug === slug);
  return (
    <main className="column">
      <Section title={cat?.name ?? slug}>
        {cat?.description ? <p style={{ marginBottom: 16 }}>{cat.description}</p> : null}
        <PostList items={page.posts} emptyText="এই ক্যাটাগরিতে এখনো পোস্ট নেই।" />
        <LoadMore initialCursor={page.next_cursor} query={{ category: slug }} initialIds={page.posts.map((p) => p.id)} />
      </Section>
    </main>
  );
}
