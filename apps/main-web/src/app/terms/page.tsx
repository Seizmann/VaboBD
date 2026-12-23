import type { Metadata } from "next";
import { StubPage } from "@/components/ui";

export const metadata: Metadata = { title: "Terms of Service" };

export default function Page() {
  return (
    <StubPage title="Terms of Service">
      <p>Terms of Service-এর চূড়ান্ত লেখা শীঘ্রই আসছে (launch-এর আগে প্রকাশ হবে)।</p>
    </StubPage>
  );
}
