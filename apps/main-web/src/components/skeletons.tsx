// Skeleton placeholders shaped like the real content, so navigation and
// client fetches show structure instead of a blank page or a lone
// "লোড হচ্ছে…" line, and content lands without layout shift. Shimmer is
// CSS-only (.skl in globals.css) and stops under prefers-reduced-motion.

function Line({ w = "100%", h = 14 }: { w?: string; h?: number }) {
  return <span className="skl skl-line" style={{ width: w, height: h }} />;
}

function Shell({
  label,
  children,
}: {
  label: string;
  children: React.ReactNode;
}) {
  return (
    <div role="status" aria-label={label}>
      <span className="sr-only">{label}</span>
      <div aria-hidden="true">{children}</div>
    </div>
  );
}

export function PostRowSkeleton() {
  return (
    <div className="post-row skl-row">
      <span className="skl skl-thumb" />
      <div className="post-row-main skl-lines">
        <Line w="82%" h={17} />
        <Line w="58%" />
        <Line w="34%" h={12} />
      </div>
    </div>
  );
}

export function PostListSkeleton({ rows = 5 }: { rows?: number }) {
  return (
    <Shell label="পোস্ট লোড হচ্ছে">
      <div className="post-list">
        {Array.from({ length: rows }, (_, i) => (
          <PostRowSkeleton key={i} />
        ))}
      </div>
    </Shell>
  );
}

function SectionSkeleton({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <section className="section">
      <h2 className="section-header">{title}</h2>
      <div className="section-body">{children}</div>
    </section>
  );
}

export function HomeSkeleton() {
  return (
    <main className="column">
      <div className="cta-search" aria-hidden="true">
        <span className="skl skl-cta" />
        <span className="skl skl-search" />
      </div>
      <SectionSkeleton title="Featured Posts">
        <div className="featured-grid" aria-hidden="true">
          <div className="hero-card skl-lines">
            <span className="skl skl-hero" />
            <Line w="88%" h={24} />
            <Line w="64%" />
          </div>
          <div className="featured-side">
            {[0, 1].map((i) => (
              <div className="side-card skl-lines" key={i}>
                <span className="skl skl-side" />
                <Line w="80%" h={18} />
                <Line w="45%" h={12} />
              </div>
            ))}
          </div>
        </div>
      </SectionSkeleton>
      <div className="home-cols">
        <SectionSkeleton title="Hot Posts">
          <PostListSkeleton rows={4} />
        </SectionSkeleton>
        <SectionSkeleton title="Recent Posts">
          <PostListSkeleton rows={4} />
        </SectionSkeleton>
      </div>
    </main>
  );
}

export function PostPageSkeleton() {
  return (
    <main className="column">
      <Shell label="পোস্ট লোড হচ্ছে">
        <article className="post-box skl-lines">
          <Line w="22%" h={22} />
          <Line w="92%" h={34} />
          <Line w="70%" h={34} />
          <div className="skl-meta">
            <span className="skl skl-avatar" />
            <div className="skl-lines skl-grow">
              <Line w="30%" />
              <Line w="45%" h={12} />
            </div>
          </div>
          <span className="skl skl-hero" />
          <Line />
          <Line />
          <Line w="94%" />
          <Line w="88%" />
          <Line w="96%" />
          <Line w="60%" />
        </article>
      </Shell>
    </main>
  );
}

export function ListPageSkeleton({ title }: { title?: string }) {
  return (
    <main className="column">
      {title ? <h1 className="page-title">{title}</h1> : null}
      <PostListSkeleton rows={6} />
    </main>
  );
}

export function ProfileSkeleton() {
  return (
    <main className="column page-main">
      <Shell label="Profile লোড হচ্ছে">
        <div className="profile-head skl-profile">
          <span className="skl skl-avatar-lg" />
          <Line w="34%" h={24} />
          <Line w="52%" />
          <div className="profile-stats">
            {[0, 1, 2].map((i) => (
              <div key={i} className="skl-lines skl-center">
                <Line w="44px" h={20} />
                <Line w="56px" h={12} />
              </div>
            ))}
          </div>
          <span className="skl skl-pill" />
        </div>
      </Shell>
      <SectionSkeleton title="পোস্টসমূহ">
        <PostListSkeleton rows={4} />
      </SectionSkeleton>
    </main>
  );
}

export function NotificationsSkeleton() {
  return (
    <Shell label="Notification লোড হচ্ছে">
      <div className="notification-list">
        {Array.from({ length: 5 }, (_, i) => (
          <div className="notification skl-lines" key={i}>
            <Line w={i % 2 ? "72%" : "86%"} />
            <Line w="28%" h={12} />
          </div>
        ))}
      </div>
    </Shell>
  );
}

export function WalletSkeleton() {
  return (
    <Shell label="Wallet লোড হচ্ছে">
      <div className="wallet-cards">
        {Array.from({ length: 4 }, (_, i) => (
          <div className="wallet-card skl-lines" key={i}>
            <Line w="62%" h={13} />
            <Line w="48%" h={24} />
            <Line w="70%" h={12} />
          </div>
        ))}
      </div>
      <div className="notification-list">
        {Array.from({ length: 4 }, (_, i) => (
          <div className="notification skl-lines" key={i}>
            <Line w="56%" />
            <Line w="34%" h={12} />
          </div>
        ))}
      </div>
    </Shell>
  );
}

export function CommentsSkeleton() {
  return (
    <Shell label="মন্তব্য লোড হচ্ছে">
      <div className="comment-list">
        {Array.from({ length: 3 }, (_, i) => (
          <div className="comment skl-comment" key={i}>
            <span className="skl skl-avatar" />
            <div className="skl-lines skl-grow">
              <Line w="30%" />
              <Line w="92%" />
              <Line w="64%" />
            </div>
          </div>
        ))}
      </div>
    </Shell>
  );
}

export function EditorSkeleton() {
  return (
    <div>
      <Shell label="Editor লোড হচ্ছে">
        <div className="skl-lines">
          <Line w="18%" h={30} />
          <Line h={52} />
          <Line h={120} />
          <Line h={180} />
        </div>
      </Shell>
    </div>
  );
}
