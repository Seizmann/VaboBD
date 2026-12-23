"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { apiPost, fetchMe, type Me } from "@/lib/api";

export function HeaderAuth() {
  const router = useRouter();
  const [me, setMe] = useState<Me | null | undefined>(undefined);

  useEffect(() => {
    let alive = true;
    fetchMe().then((m) => {
      if (alive) setMe(m);
    });
    return () => {
      alive = false;
    };
  }, []);

  if (me === undefined) return <div className="header-auth" aria-hidden="true" />;
  if (!me) {
    return (
      <div className="header-auth">
        <Link href="/login" className="auth-login">
          Login
        </Link>
        <Link href="/register" className="auth-signup">
          Signup
        </Link>
      </div>
    );
  }
  return (
    <div className="header-auth">
      <Link href="/my-posts" className="auth-login">
        আমার পোস্ট
      </Link>
      <Link href={`/@${me.username}`} className="auth-login">
        {me.display_name}
      </Link>
      <button
        type="button"
        className="auth-signup"
        style={{ border: "none" }}
        onClick={async () => {
          await apiPost("/api/v1/auth/logout", {}).catch(() => null);
          setMe(null);
          router.push("/");
          router.refresh();
        }}
      >
        Logout
      </button>
    </div>
  );
}
