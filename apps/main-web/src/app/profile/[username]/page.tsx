import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { fetchPosts, fetchProfile, formatDate } from "@/lib/api";
import { Avatar, PostList, Section, VerifiedBadge } from "@/components/ui";
import { LoadMore } from "@/components/load-more";
import { ProfileStats } from "@/components/engagement";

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
        <div className="profile-cover" aria-hidden="true" />
        <div className="profile-avatar">
          <Avatar name={displayName} size={104} src={profile?.avatar_url} mediaId={profile?.avatar_media_id} username={profile?.username ?? username} />
        </div>
        <h1 className="profile-name-row">
          <span className="profile-name">{displayName}</span>
          <VerifiedBadge
            verified={profile?.is_verified ?? author?.is_verified}
            size={22}
          />
        </h1>
        {profile?.trainer_status === "approved" ? (
          <p className="profile-badges">
            <span className="role-badge">
              {profile.is_founding_trainer ? "Founding Trainer" : "Trainer"}
            </span>
          </p>
        ) : null}
        <p className="profile-username">@{profile?.username ?? username}</p>
        {profile?.bio ? <p className="profile-bio">{profile.bio}</p> : null}
        {profile ? (
          <p className="eng-note profile-joined">
            {formatDate(profile.joined_at)} থেকে VaboBD-তে
          </p>
        ) : null}
        <ProfileStats
          username={profile?.username ?? username}
          postCount={profile?.post_count ?? page.posts.length}
          followerCount={profile?.follower_count ?? 0}
          followingCount={profile?.following_count ?? 0}
        />
      </div>
      <Section title="পোস্টসমূহ">
        <PostList items={page.posts} emptyText="এখনো কোনো পোস্ট প্রকাশ হয়নি।" />
        <LoadMore initialCursor={page.next_cursor} query={{ author: username }} initialIds={page.posts.map((p) => p.id)} />
      </Section>
    </main>
  );
}
