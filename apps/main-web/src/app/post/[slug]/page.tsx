import type { Metadata } from "next";
import Link from "next/link";
import { notFound, permanentRedirect } from "next/navigation";
import { SITE_URL, fetchPost, fetchPosts, formatCount, formatDate } from "@/lib/api";
import { Avatar, PostList, Section } from "@/components/ui";
import { Blocks } from "@/components/blocks";
import { Comments, FollowButton, PostEngagement } from "@/components/engagement";
import { ViewTracker } from "@/components/view-tracker";

type Props = { params: Promise<{ slug: string }> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { slug } = await params;
  const result = await fetchPost(slug);
  if (!result || "redirect" in result) return { title: "পোস্ট" };
  const post = result.post;
  return {
    title: post.title,
    description: post.excerpt || post.title,
    alternates: { canonical: `/post/${post.slug}` },
    openGraph: {
      type: "article",
      title: post.title,
      description: post.excerpt || post.title,
      url: `/post/${post.slug}`,
      publishedTime: post.published_at ?? undefined,
      modifiedTime: post.updated_at,
      authors: [post.author.display_name],
      tags: post.tags,
      images: post.image_url ? [{ url: post.image_url, width: 1200, height: 630 }] : undefined,
    },
    twitter: {
      card: "summary_large_image",
      title: post.title,
      description: post.excerpt || post.title,
      images: post.image_url ? [post.image_url] : undefined,
    },
  };
}

export default async function PostPage({ params }: Props) {
  const { slug } = await params;
  const result = await fetchPost(slug);
  if (!result) notFound();
  if ("redirect" in result) permanentRedirect(`/post/${result.redirect}`);
  const post = result.post;
  const related = await fetchPosts({ category: post.category.slug, limit: 6 });
  const relatedPosts = related.posts.filter((p) => p.id !== post.id).slice(0, 4);

  const jsonLd = {
    "@context": "https://schema.org",
    "@type": "Article",
    headline: post.title,
    description: post.excerpt || post.title,
    datePublished: post.published_at,
    dateModified: post.updated_at,
    author: { "@type": "Person", name: post.author.display_name },
    publisher: { "@type": "Organization", name: "VaboBD.top" },
    mainEntityOfPage: `${SITE_URL}/post/${post.slug}`,
    ...(post.image_url ? { image: [post.image_url] } : {}),
  };

  return (
    <main className="column">
      <ViewTracker slug={post.slug} />
      <script
        type="application/ld+json"
        dangerouslySetInnerHTML={{ __html: JSON.stringify(jsonLd) }}
      />
      <article className="post-box">
        <span className="post-category">
          <Link href={`/category/${post.category.slug}`}>{post.category.name}</Link>
        </span>
        {post.is_ai_generated ? (
          <span className="ai-label">VaboBD Official · AI সহায়তায় তৈরি</span>
        ) : null}
        <h1 className="post-title">{post.title}</h1>
        <div className="post-meta">
          <Avatar name={post.author.display_name} src={post.author.avatar_url} mediaId={post.author.avatar_media_id} username={post.author.username} />
          <div>
            <div className="meta-text">
              <Link href={`/@${post.author.username}`} style={{ fontWeight: 700 }}>
                {post.author.display_name}
              </Link>
            </div>
            <div className="meta-sub">
              {formatDate(post.published_at)} • {formatCount(post.view_count)} বার পড়া
            </div>
          </div>
        </div>

        {post.image_url ? (
          <figure className="post-hero">
            {/* eslint-disable-next-line @next/next/no-img-element -- featured/OG CDN image */}
            <img src={post.image_url} alt={post.image_alt ?? ""} />
          </figure>
        ) : null}

        <div className="body-text">
          <Blocks blocks={post.block_json} />
        </div>

        {post.tags.length > 0 ? (
          <div className="tag-row" aria-label="Tag">
            {post.tags.map((t) => (
              <Link key={t} href={`/tag/${encodeURIComponent(t)}`} className="tag-chip">
                #{t}
              </Link>
            ))}
          </div>
        ) : null}

        <PostEngagement
          slug={post.slug}
          postId={post.id}
          initialLikeCount={post.like_count ?? 0}
          initialCommentCount={post.comment_count ?? 0}
        />

        <div className="author-card">
          <Avatar name={post.author.display_name} size={56} src={post.author.avatar_url} mediaId={post.author.avatar_media_id} username={post.author.username} />
          <div>
            <Link href={`/@${post.author.username}`}>{post.author.display_name}</Link>
            <p>
              @{post.author.username} — VaboBD-তে লিখছেন। তাঁর আরও পোস্ট পড়তে
              profile-এ যান।
            </p>
            <FollowButton username={post.author.username} />
          </div>
        </div>
      </article>

      <Comments slug={post.slug} />

      {relatedPosts.length > 0 ? (
        <Section title="আরও পড়ুন">
          <PostList items={relatedPosts} />
        </Section>
      ) : null}
    </main>
  );
}
