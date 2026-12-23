import type { Metadata } from "next";
import { StubPage } from "@/components/ui";

export const metadata: Metadata = { title: "যোগাযোগ" };

export default function Page() {
  return (
    <StubPage title="যোগাযোগ">
      <p>যোগাযোগের ঠিকানা শীঘ্রই এখানে দেওয়া হবে।</p>
    </StubPage>
  );
}
