import Link from "next/link";
import {
  formatCount,
  formatDate,
  type Category,
  type Post,
} from "@/lib/api";
import { HeaderAuth } from "./header-auth";

/*
 * VaboBD.top final design (Figma sfZQlIDjNIRIg1FyP0yCFp, via the approved
 * prototype): cream background, dark green + gold, serif logo, pill nav,
 * white rounded cards. Search is VaboBD's own search.
 */

export function Logo({ className = "site-title" }: { className?: string }) {
  return (
    <Link href="/" className={className}>
      VaboBD<span className="dot-top">.top</span>
    </Link>
  );
}

export function Header() {
  return (
    <header className="site-header">
      <div className="column">
        <div className="header-top">
          <Logo />
          <HeaderAuth />
        </div>
        <nav className="main-nav" aria-label="প্রধান">
          <Link href="/" className="nav-link active">
            হোম
          </Link>
          <Link href="/categories" className="nav-link">
            ক্যাটাগরি
          </Link>
          <Link href="/search" className="nav-link">
            খুঁজুন
          </Link>
          <Link href="/write" className="nav-link nav-write">
            লিখুন
          </Link>
        </nav>
      </div>
    </header>
  );
}

export function Footer() {
  return (
    <footer className="site-footer">
      <div className="footer-box">
        <Logo className="footer-logo" />
        <div className="footer-links">
          <Link href="/about">আমাদের সম্পর্কে</Link>
          <Link href="/contact">যোগাযোগ</Link>
          <Link href="/privacy">Privacy</Link>
          <Link href="/terms">Terms</Link>
          <Link href="/feed.xml">RSS</Link>
        </div>
        <hr />
        <p>© {new Date().getFullYear()} VaboBD.top — জানার জন্য, শেখার জন্য</p>
      </div>
    </footer>
  );
}

export function TrainerCta() {
  return (
    <Link href="/write" className="trainer-cta">
      <span>Trainer হোন! নিজের জানা জিনিস সবার সঙ্গে ভাগ করুন।</span>
      <span className="arrow" aria-hidden="true">
        →
      </span>
    </Link>
  );
}

export function SearchBox({ defaultValue = "" }: { defaultValue?: string }) {
  return (
    <form className="search-box" action="/search" method="get" role="search">
      <input
        type="search"
        name="q"
        defaultValue={defaultValue}
        placeholder="খুঁজুন..."
        aria-label="খুঁজুন"
      />
      <button type="submit" aria-label="খুঁজুন">
        <svg
          width="21"
          height="21"
          viewBox="0 0 24 24"
          fill="none"
          stroke="#ffffff"
          strokeWidth="2.4"
          strokeLinecap="round"
          aria-hidden="true"
        >
          <circle cx="10.5" cy="10.5" r="6.5" />
          <path d="M15.8 15.8 21 21" />
        </svg>
      </button>
    </form>
  );
}

export function Section({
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

const AVATAR_COLORS = ["#0a3d2c", "#b08d4c", "#7a4a2b", "#34558b", "#6b3a5b"];

export function Avatar({ name, size = 40 }: { name: string; size?: number }) {
  const color =
    AVATAR_COLORS[
      [...name].reduce((a, c) => a + c.charCodeAt(0), 0) % AVATAR_COLORS.length
    ];
  return (
    <span
      className="avatar"
      style={{ background: color, width: size, height: size, fontSize: size * 0.42 }}
      aria-hidden="true"
    >
      {name.trim().charAt(0).toUpperCase() || "V"}
    </span>
  );
}

/* Placeholder art when a post has no featured image yet (prototype style). */
export function ThumbArt({ post, wide = false }: { post: Post; wide?: boolean }) {
  if (post.image_url) {
    // eslint-disable-next-line @next/next/no-img-element -- CDN media URL, dimensions unknown
    return <img src={post.image_url} alt={post.image_alt ?? ""} loading="lazy" />;
  }
  const letter = (post.category?.name ?? "V").charAt(0);
  const w = wide ? 640 : 184;
  const h = wide ? 360 : 184;
  const id = `g-${post.id}-${wide ? "w" : "s"}`;
  return (
    <svg
      viewBox={`0 0 ${w} ${h}`}
      role="img"
      aria-label={post.title}
      preserveAspectRatio="xMidYMid slice"
      style={{ width: "100%", height: "100%", display: "block" }}
    >
      <defs>
        <linearGradient id={id} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor="#0e4d37" />
          <stop offset="100%" stopColor="#1b1814" stopOpacity="0.55" />
        </linearGradient>
      </defs>
      <rect width={w} height={h} fill={`url(#${id})`} />
      <circle cx={w * 0.82} cy={h * 0.1} r={h * 0.55} fill="rgba(255,255,255,0.13)" />
      <circle cx={w * 0.08} cy={h * 1.02} r={h * 0.5} fill="rgba(255,255,255,0.10)" />
      <text
        x={w / 2}
        y={h / 2 + (wide ? 34 : 24)}
        textAnchor="middle"
        fontSize={wide ? 96 : 64}
        fontWeight="700"
        fill="#ffffff"
        fontFamily="Arial, sans-serif"
      >
        {letter}
      </text>
    </svg>
  );
}

export function PostMeta({ post }: { post: Post }) {
  return (
    <p className="post-row-meta">
      <Link href={`/@${post.author.username}`}>{post.author.display_name}</Link>
      {" • "}
      {formatDate(post.published_at)}
      {" • "}
      {formatCount(post.view_count)} বার পড়া
    </p>
  );
}

export function PostRow({ post }: { post: Post }) {
  return (
    <article className="post-row">
      <Link
        href={`/post/${post.slug}`}
        className="post-row-thumb"
        aria-hidden="true"
        tabIndex={-1}
      >
        <span className="thumb">
          <ThumbArt post={post} />
        </span>
      </Link>
      <div className="post-row-main">
        <h3 className="post-row-title">
          <Link href={`/post/${post.slug}`}>{post.title}</Link>
        </h3>
        {post.excerpt ? <p className="post-excerpt">{post.excerpt}</p> : null}
        <PostMeta post={post} />
      </div>
    </article>
  );
}

export function PostList({
  items,
  emptyText = "কোনো পোস্ট পাওয়া যায়নি।",
}: {
  items: Post[];
  emptyText?: string;
}) {
  if (items.length === 0) return <div className="empty-state">{emptyText}</div>;
  return (
    <div className="post-list">
      {items.map((p) => (
        <PostRow key={p.id} post={p} />
      ))}
    </div>
  );
}

/* Categories: clean text rows only — no image/icon. */
export function CategoryList({
  categories,
  twoCol = false,
}: {
  categories: Category[];
  twoCol?: boolean;
}) {
  if (categories.length === 0) {
    return <div className="empty-state">ক্যাটাগরি শীঘ্রই আসছে।</div>;
  }
  return (
    <div className={`category-list${twoCol ? " two-col" : ""}`}>
      {categories.map((c) => (
        <Link key={c.slug} href={`/category/${c.slug}`} className="category-row">
          <span className="category-name">{c.name}</span>
          <span className="category-count">{formatCount(c.post_count)}</span>
          <span className="category-arrow" aria-hidden="true">
            ›
          </span>
        </Link>
      ))}
    </div>
  );
}

export function StubPage({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <main className="column page-main">
      <Section title={title}>
        <div className="box-pad body-text" style={{ marginTop: 0 }}>
          {children}
        </div>
      </Section>
    </main>
  );
}
