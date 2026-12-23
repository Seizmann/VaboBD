import { Suspense } from "react";
import type { Metadata } from "next";
import { VerifyEmail } from "@/components/auth-forms";

export const metadata: Metadata = { title: "Email verify", robots: { index: false } };

export default function Page() {
  return (
    <main className="column page-main">
      <div className="box-pad auth-card">
        <h1 className="page-title" style={{ marginTop: 0 }}>Email verify</h1>
        <Suspense>
          <VerifyEmail />
        </Suspense>
      </div>
    </main>
  );
}
