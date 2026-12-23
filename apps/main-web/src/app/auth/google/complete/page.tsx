import { Suspense } from "react";
import type { Metadata } from "next";
import { GoogleCompleteForm } from "@/components/auth-forms";

export const metadata: Metadata = { title: "আরেক ধাপ", robots: { index: false } };

export default function Page() {
  return (
    <main className="column page-main">
      <div className="box-pad auth-card">
        <h1 className="page-title" style={{ marginTop: 0 }}>আরেক ধাপ</h1>
        <Suspense>
          <GoogleCompleteForm />
        </Suspense>
      </div>
    </main>
  );
}
