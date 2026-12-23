import { Suspense } from "react";
import type { Metadata } from "next";
import { ForgotPasswordForm } from "@/components/auth-forms";

export const metadata: Metadata = { title: "Password ভুলে গেছেন?", robots: { index: false } };

export default function Page() {
  return (
    <main className="column page-main">
      <div className="box-pad auth-card">
        <h1 className="page-title" style={{ marginTop: 0 }}>Password ভুলে গেছেন?</h1>
        <Suspense>
          <ForgotPasswordForm />
        </Suspense>
      </div>
    </main>
  );
}
