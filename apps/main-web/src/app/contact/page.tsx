import type { Metadata } from "next";
import { StubPage } from "@/components/ui";

export const metadata: Metadata = {
  title: "যোগাযোগ",
  description: "VaboBD.top-এর সঙ্গে যোগাযোগের উপায়।",
  alternates: { canonical: "/contact" },
};

export default function Page() {
  return (
    <StubPage title="যোগাযোগ">
      <div className="legal-body">
        <p className="legal-updated">সর্বশেষ হালনাগাদ: ২৪ ডিসেম্বর ২০২৬</p>

        <p>প্রশ্ন, পরামর্শ, অভিযোগ বা appeal — যেকোনো দরকারে email করো:</p>
        <div className="legal-callout"><p><b><a href="mailto:contact@vabobd.top">contact@vabobd.top</a></b></p></div>
        <h2>কী লিখলে দ্রুত উত্তর পাবে</h2>
        <ul>
          <li>তোমার username (account সংক্রান্ত হলে)।</li>
          <li>সংশ্লিষ্ট post বা page-এর link।</li>
          <li>সমস্যাটা ঠিক কোথায়, সম্ভব হলে screenshot।</li>
        </ul>
        <h2>Abuse report</h2>
        <p>কোনো post বা comment নিয়ম ভাঙলে সেখানকার report button ব্যবহার করো — সেটাই সবচেয়ে দ্রুত moderator-এর কাছে পৌঁছায়। জরুরি বা সংবেদনশীল বিষয়ে সরাসরি email করো, subject-এ “Abuse report” লিখো।</p>
        <h2>উত্তর পেতে কতদিন</h2>
        <p>আমরা ছোট দল। সাধারণত ২–৩ কর্মদিবসের মধ্যে উত্তর দেওয়ার চেষ্টা করি। Payout বা account নিরাপত্তার বিষয় অগ্রাধিকার পায়।</p>

      </div>
    </StubPage>
  );
}
