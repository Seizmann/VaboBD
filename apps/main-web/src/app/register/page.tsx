import { Suspense } from "react";
import type { Metadata } from "next";
import { RegisterForm } from "@/components/auth-forms";

export const metadata: Metadata = { title: "Signup", robots: { index: false } };

export default function Page() {
  return (
    <main className="column page-main">
      <div className="box-pad auth-card">
        <h1 className="page-title" style={{ marginTop: 0 }}>Signup</h1>
        <Suspense>
          <RegisterForm />
        </Suspense>
      </div>
    </main>
  );
}
