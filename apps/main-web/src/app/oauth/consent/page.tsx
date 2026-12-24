import { Suspense } from "react";
import type { Metadata } from "next";
import { ConsentCard } from "./consent-card";

export const metadata: Metadata = {
  title: "অনুমতি দিন",
  robots: { index: false },
};

export default function Page() {
  return (
    <main className="column page-main">
      <div className="box-pad auth-card">
        <Suspense>
          <ConsentCard />
        </Suspense>
      </div>
    </main>
  );
}
