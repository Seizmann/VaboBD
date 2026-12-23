import { Suspense } from "react";
import type { Metadata } from "next";
import { LoginForm } from "@/components/auth-forms";

export const metadata: Metadata = { title: "Login", robots: { index: false } };

export default function Page() {
  return (
    <main className="column page-main">
      <div className="box-pad auth-card">
        <h1 className="page-title" style={{ marginTop: 0 }}>Login</h1>
        <Suspense>
          <LoginForm />
        </Suspense>
      </div>
    </main>
  );
}
