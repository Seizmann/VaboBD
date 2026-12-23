import { Suspense } from "react";
import type { Metadata } from "next";
import { ResetPasswordForm } from "@/components/auth-forms";

export const metadata: Metadata = { title: "নতুন password", robots: { index: false } };

export default function Page() {
  return (
    <main className="column page-main">
      <div className="box-pad auth-card">
        <h1 className="page-title" style={{ marginTop: 0 }}>নতুন password</h1>
        <Suspense>
          <ResetPasswordForm />
        </Suspense>
      </div>
    </main>
  );
}
