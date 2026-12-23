import type { Metadata } from "next";
import Link from "next/link";
import { fetchCategories, fetchTags } from "@/lib/api";
import { CategoryList, SearchBox, Section } from "@/components/ui";

export const metadata: Metadata = {
  title: "খুঁজুন",
  robots: { index: false, follow: true },
};

type Props = { searchParams: Promise<{ q?: string }> };

// Full Bangla+Banglish search is roadmap step 11; no fake results until then.
export default async function SearchPage({ searchParams }: Props) {
  const { q } = await searchParams;
  const [categories, tags] = await Promise.all([fetchCategories(), fetchTags(20)]);
  return (
    <main className="column">
      <h1 className="page-title">খুঁজুন</h1>
      <SearchBox defaultValue={q ?? ""} />
      <p className="search-hint">
        {q
          ? `“${q}” — পূর্ণাঙ্গ search (বাংলা + Banglish) শীঘ্রই আসছে। ততদিন category/tag ধরে ঘুরে দেখুন।`
          : "পূর্ণাঙ্গ search (বাংলা + Banglish) শীঘ্রই আসছে। ততদিন category/tag ধরে ঘুরে দেখুন।"}
      </p>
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
