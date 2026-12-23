import type { Metadata } from "next";
import { fetchPosts, formatCount } from "@/lib/api";
import { Avatar, PostList, Section } from "@/components/ui";
import { LoadMore } from "@/components/load-more";

type Props = { params: Promise<{ username: string }> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { username } = await params;
  return { title: `@${username}`, alternates: { canonical: `/@${username}` } };
}

// No public profile endpoint yet: identity comes from the author's posts.
export default async function ProfilePage({ params }: Props) {
  const { username } = await params;
  const page = await fetchPosts({ author: username, limit: 10 });
  const author = page.posts[0]?.author;
  const displayName = author?.display_name ?? username;
  return (
    <main className="column page-main">
      <div className="profile-head">
        <Avatar name={displayName} size={84} />
        <h1>{displayName}</h1>
        <p className="profile-bio">@{username}</p>
        <div className="profile-stats">
          <div>
            <b>{formatCount(page.posts.length)}</b>
            <span>পোস্ট (এই পাতায়)</span>
          </div>
        </div>
      </div>
      <Section title="পোস্টসমূহ">
        <PostList items={page.posts} emptyText="এখনো কোনো পোস্ট প্রকাশ হয়নি।" />
        <LoadMore initialCursor={page.next_cursor} query={{ author: username }} />
      </Section>
    </main>
  );
}
