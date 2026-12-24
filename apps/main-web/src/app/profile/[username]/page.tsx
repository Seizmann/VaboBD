import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { fetchPosts, fetchProfile, formatCount, formatDate } from "@/lib/api";
import { Avatar, PostList, Section, VerifiedBadge } from "@/components/ui";
import { LoadMore } from "@/components/load-more";
import { ProfileActions } from "@/components/profile-actions";

type Props = { params: Promise<{ username: string }> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { username } = await params;
  const profile = await fetchProfile(username);
  return {
    title: profile ? `${profile.display_name} (@${profile.username})` : `@${username}`,
    description: profile?.bio || undefined,
    alternates: { canonical: `/@${username}` },
  };
}

export default async function ProfilePage({ params }: Props) {
  const { username } = await params;
  const [profile, page] = await Promise.all([
    fetchProfile(username),
    fetchPosts({ author: username, limit: 10 }),
  ]);
  // API down: fall back to author identity from posts (step 7 behaviour).
  // No profile and no posts: real 404.
  const author = page.posts[0]?.author;
  if (!profile && !author) notFound();
  const displayName = profile?.display_name ?? author?.display_name ?? username;
  return (
    <main className="column page-main">
      <div className="profile-head">
        <Avatar name={displayName} size={84} src={profile?.avatar_url} mediaId={profile?.avatar_media_id} username={profile?.username ?? username} />
        <h1>
          {displayName}
          <VerifiedBadge
            verified={profile?.is_verified ?? author?.is_verified}
            size={22}
          />
          {profile?.trainer_status === "approved" ? (
            <span className="role-badge">
              {profile.is_founding_trainer ? "Founding Trainer" : "Trainer"}
            </span>
          ) : null}
        </h1>
        <p className="profile-bio">
          @{profile?.username ?? username}
          {profile?.bio ? ` — ${profile.bio}` : ""}
        </p>
        {profile ? (
          <p className="eng-note">{formatDate(profile.joined_at)} থেকে VaboBD-তে</p>
        ) : null}
        <div className="profile-stats">
          <div>
            <b>{formatCount(profile?.post_count ?? page.posts.length)}</b>
            <span>পোস্ট</span>
          </div>
          <div>
            <b>{formatCount(profile?.follower_count ?? 0)}</b>
            <span>Follower</span>
          </div>
          <div>
            <b>{formatCount(profile?.following_count ?? 0)}</b>
            <span>Following</span>
          </div>
        </div>
        <div className="profile-follow">
          <ProfileActions username={profile?.username ?? username} />
        </div>
      </div>
      <Section title="পোস্টসমূহ">
        <PostList items={page.posts} emptyText="এখনো কোনো পোস্ট প্রকাশ হয়নি।" />
        <LoadMore initialCursor={page.next_cursor} query={{ author: username }} />
      </Section>
    </main>
  );
}
