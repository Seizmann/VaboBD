import type { Metadata } from "next";
import { StubPage } from "@/components/ui";

export const metadata: Metadata = { title: "Privacy Policy" };

export default function Page() {
  return (
    <StubPage title="Privacy Policy">
      <p>Privacy Policy-র চূড়ান্ত লেখা শীঘ্রই আসছে (launch-এর আগে প্রকাশ হবে)।</p>
    </StubPage>
  );
}
