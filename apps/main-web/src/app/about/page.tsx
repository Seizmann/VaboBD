import type { Metadata } from "next";
import { StubPage } from "@/components/ui";

export const metadata: Metadata = { title: "আমাদের সম্পর্কে" };

export default function Page() {
  return (
    <StubPage title="আমাদের সম্পর্কে">
      <p>VaboBD.top — বাংলায় জানার আর শেখার জায়গা। টিপস, ট্রিকস, প্রযুক্তি, শিক্ষা আর প্রতিদিনের কাজের তথ্য সহজ বাংলায়, নিজে test করে লেখা। বিস্তারিত পরিচিতি শীঘ্রই আসছে।</p>
    </StubPage>
  );
}
