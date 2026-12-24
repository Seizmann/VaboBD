import Link from "next/link";
import { fetchCategories, fetchPosts } from "@/lib/api";
import {
  CategoryList,
  PostList,
  PostMeta,
  SearchBox,
  Section,
  ThumbArt,
  TrainerCta,
} from "@/components/ui";
import { LoadMore } from "@/components/load-more";

export default async function HomePage() {
  const [featured, hot, recent, categories] = await Promise.all([
    fetchPosts({ sort: "featured", limit: 3 }),
    fetchPosts({ sort: "hot", limit: 5 }),
    fetchPosts({ sort: "recent", limit: 10 }),
    fetchCategories(),
  ]);
  const hero = featured.posts[0];
  const side = featured.posts.slice(1, 3);

  return (
    <main className="column">
      <div className="cta-search">
        <TrainerCta />
        <SearchBox />
      </div>

      <Section title="Featured Posts">
        {hero ? (
          <div className="featured-grid">
            <article className="hero-card">
              <Link href={`/post/${hero.slug}`} className="hero-thumb" style={{ display: "block" }}>
                <ThumbArt post={hero} wide />
              </Link>
              <h3 className="hero-title">
                <Link href={`/post/${hero.slug}`}>{hero.title}</Link>
              </h3>
              {hero.excerpt ? <p className="post-excerpt">{hero.excerpt}</p> : null}
              <PostMeta post={hero} />
            </article>
            <div className="featured-side">
              {side.map((p) => (
                <article className="side-card" key={p.id}>
                  <Link href={`/post/${p.slug}`} className="side-thumb" style={{ display: "block" }}>
                    <ThumbArt post={p} wide />
                  </Link>
                  <h3 className="side-title">
                    <Link href={`/post/${p.slug}`}>{p.title}</Link>
                  </h3>
                  <PostMeta post={p} />
                </article>
              ))}
            </div>
          </div>
        ) : (
          <div className="empty-state">
            Featured পোস্ট শীঘ্রই আসছে। প্রথম পোস্টটা আপনিই লিখুন!
          </div>
        )}
      </Section>

      <div className="home-cols">
        <Section title="Hot Posts">
          <PostList items={hot.posts} emptyText="Hot পোস্ট শীঘ্রই আসছে।" />
        </Section>
        <Section title="Recent Posts">
          <PostList items={recent.posts} emptyText="এখনো কোনো পোস্ট প্রকাশ হয়নি।" />
          <LoadMore initialCursor={recent.next_cursor} query={{ sort: "recent" }} initialIds={recent.posts.map((p) => p.id)} />
        </Section>
      </div>

      <Section title="সব Category">
        <CategoryList categories={categories} twoCol />
      </Section>
    </main>
  );
}
