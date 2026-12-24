import type { Metadata } from "next";
import Link from "next/link";
import { fetchCategories, fetchSearch, fetchTags, formatCount } from "@/lib/api";
import { CategoryList, PostRow, SearchBox, Section } from "@/components/ui";
import { LoadMore } from "@/components/load-more";

export const metadata: Metadata = {
  title: "খুঁজুন",
  robots: { index: false, follow: true },
};

type Props = { searchParams: Promise<{ q?: string }> };

// Bangla + Banglish search (roadmap step 11): FTS + trigram + synonyms.
export default async function SearchPage({ searchParams }: Props) {
  const { q } = await searchParams;
  const query = (q ?? "").trim();
  const [result, categories, tags] = await Promise.all([
    query ? fetchSearch(query) : Promise.resolve(null),
    fetchCategories(),
    fetchTags(20),
  ]);
  return (
    <main className="column">
      <h1 className="page-title">খুঁজুন</h1>
      <SearchBox defaultValue={query} />
      {result ? (
        result.total > 0 ? (
          <>
            <p className="search-hint">
              “{query}” — {formatCount(result.total)}টি পোস্ট পাওয়া গেছে
            </p>
            <div className="post-list" style={{ marginTop: 14 }}>
              {result.posts.map((p) => (
                <PostRow key={p.id} post={p} />
              ))}
            </div>
            <LoadMore
              initialCursor={result.next_cursor}
              query={{ q: query }}
              endpoint="/api/v1/search"
              initialIds={result.posts.map((p) => p.id)}
            />
          </>
        ) : (
          <p className="search-hint">
            “{query}” দিয়ে কোনো পোস্ট পাওয়া যায়নি। বানান বদলে বা বাংলা/Banglish
            দুইভাবেই চেষ্টা করে দেখুন — যেমন “বিকাশ” অথবা “bkash”।
          </p>
        )
      ) : (
        <p className="search-hint">
          বাংলা বা Banglish — যেভাবেই লিখুন, খুঁজে পাবেন। যেমন “বিকাশ” অথবা “bkash”।
        </p>
      )}
      {tags.length > 0 ? (
        <Section title="জনপ্রিয় Tag">
          <div className="tag-row" style={{ marginTop: 0 }}>
            {tags.map((t) => (
              <Link key={t.slug} href={`/tag/${t.slug}`} className="tag-chip">
                #{t.name}
              </Link>
            ))}
          </div>
        </Section>
      ) : null}
      <Section title="সব Category">
        <CategoryList categories={categories} twoCol />
      </Section>
    </main>
  );
}
