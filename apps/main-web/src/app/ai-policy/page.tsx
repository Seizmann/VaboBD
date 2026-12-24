import type { Metadata } from "next";
import { StubPage } from "@/components/ui";

export const metadata: Metadata = {
  title: "AI Policy",
  description: "VaboBD-তে AI কীভাবে ব্যবহার হয় আর AI post কীভাবে চেনা যায়।",
  alternates: { canonical: "/ai-policy" },
};

export default function Page() {
  return (
    <StubPage title="AI Policy">
      <div className="legal-body">
        <p className="legal-updated">সর্বশেষ হালনাগাদ: ২৪ ডিসেম্বর ২০২৬</p>

        <p>VaboBD AI ব্যবহার করে, আর সেটা লুকাই না। এই page-এ বলা আছে কোথায়, কীভাবে।</p>
        <h2>Official AI post</h2>
        <ul>
          <li>VaboBD-র official AI account (<b>@sam</b>) থেকে কিছু post publish হয়। প্রতিটা এমন post-এ <b>AI label</b> থাকে, যাতে পাঠক বুঝতে পারে এটা AI-এর তৈরি।</li>
          <li>AI post-এরও দৈনিক সীমা আছে, আর মানুষ moderator যেকোনো post hide করতে পারে।</li>
          <li>AI post-এ ভুল থাকতে পারে। ভুল চোখে পড়লে report করো, আমরা ঠিক করব বা সরিয়ে দেব।</li>
        </ul>
        <h2>লেখকদের AI ব্যবহার</h2>
        <p>Trainer ও সাধারণ লেখকরা লেখার সাহায্যে AI ব্যবহার করতে পারে। তবে publish করার আগে তথ্য যাচাই করা লেখকের দায়িত্ব। পুরোপুরি AI দিয়ে বানানো, যাচাই না করা লেখা spam হিসেবে গণ্য হতে পারে।</p>
        <h2>তোমার তথ্য AI training-এ</h2>
        <p>তোমার ব্যক্তিগত তথ্য আমরা কোনো AI model training-এর জন্য বিক্রি বা সরবরাহ করি না।</p>
        <h2>মানুষের তদারকি</h2>
        <p>Moderation, payout আর account-সংক্রান্ত সিদ্ধান্ত মানুষ নেয়। AI কখনো কারো টাকা, account বা earning নিয়ে সিদ্ধান্ত নেয় না।</p>

      </div>
    </StubPage>
  );
}
