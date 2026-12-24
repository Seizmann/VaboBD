import type { Metadata } from "next";
import { StubPage } from "@/components/ui";

export const metadata: Metadata = {
  title: "Terms of Service",
  description: "VaboBD.top ব্যবহারের শর্তাবলি।",
  alternates: { canonical: "/terms" },
};

export default function Page() {
  return (
    <StubPage title="Terms of Service">
      <div className="legal-body">
        <p className="legal-updated">সর্বশেষ হালনাগাদ: ২৪ ডিসেম্বর ২০২৬</p>

        <p>VaboBD.top ব্যবহার করলে তুমি এই শর্তগুলো মেনে নিচ্ছ। সহজ ভাষায় লেখা, তবু পুরোটা পড়ে নাও।</p>
        <h2>Account</h2>
        <ul>
          <li>সঠিক তথ্য দিয়ে account খুলতে হবে। একজনের একাধিক account দিয়ে earning বা সুবিধা নেওয়া নিষেধ।</li>
          <li>Password গোপন রাখা তোমার দায়িত্ব। তোমার account থেকে হওয়া কাজের দায়ও তোমার।</li>
          <li>১৩ বছরের কম বয়সীরা account খুলতে পারবে না।</li>
        </ul>
        <h2>তোমার content, তোমার অধিকার</h2>
        <p>তুমি যা লেখো বা upload করো, তার copyright তোমারই থাকে। VaboBD-তে publish করে তুমি আমাদের সেই content site-এ দেখানো, প্রচার করা আর service চালানোর জন্য প্রয়োজনীয় license দিচ্ছ। এই license-এর বাইরে তোমার লেখা আমরা বিক্রি করি না। Post delete করলে এই license শেষ হয়ে যায়, তবে backup থেকে মুছতে কিছুটা সময় লাগতে পারে।</p>
        <h2>যা করা যাবে না</h2>
        <ul>
          <li>অন্যের লেখা, ছবি বা কাজ নিজের বলে চালানো (plagiarism)।</li>
          <li>Spam, ভুয়া তথ্য ছড়ানো, হয়রানি, ঘৃণা বা সহিংসতায় উসকানি।</li>
          <li>অশ্লীল বা প্রাপ্তবয়স্কদের content।</li>
          <li>অবৈধ পণ্য, সেবা বা প্রতারণামূলক scheme-এর প্রচার।</li>
          <li>Bot, fake view বা যেকোনো কৌশলে earning বাড়ানো।</li>
          <li>Site-এর নিরাপত্তা ভাঙার বা অন্যের account-এ ঢোকার চেষ্টা।</li>
        </ul>
        <p>বিস্তারিত <a href="/content-policy">Content Policy</a>-তে আছে।</p>
        <h2>Moderation</h2>
        <p>নতুন user-এর post review হয়ে publish হয়। বিশ্বস্ত user সরাসরি publish করতে পারে। নিয়ম ভাঙলে আমরা post hide বা delete করতে পারি, earning বাতিল করতে পারি, আর account suspend বা ban করতে পারি। সিদ্ধান্ত ভুল মনে হলে <a href="/contact">যোগাযোগ</a> করে appeal করা যাবে।</p>
        <h2>Earning</h2>
        <p>Trainer-দের earning Vabna দিয়ে হিসাব হয়। এর নিয়ম আলাদা করে <a href="/earning-rules">Earning Rules</a>-এ দেওয়া আছে, এবং সেটা এই শর্তের অংশ।</p>
        <h2>Service যেমন আছে</h2>
        <p>আমরা site সচল ও নিরাপদ রাখতে চেষ্টা করি, কিন্তু নিরবচ্ছিন্ন service-এর গ্যারান্টি দিই না। Post-এর তথ্যের সঠিকতার দায় লেখকের; গুরুত্বপূর্ণ সিদ্ধান্তের আগে নিজে যাচাই করে নাও। আইন যতটা অনুমতি দেয়, পরোক্ষ ক্ষতির জন্য VaboBD দায়ী থাকবে না।</p>
        <h2>আইন</h2>
        <p>এই শর্ত বাংলাদেশের আইন অনুযায়ী পরিচালিত হবে।</p>
        <h2>পরিবর্তন</h2>
        <p>শর্ত বদলালে এই page-এ তারিখসহ জানানো হবে। পরিবর্তনের পর site ব্যবহার চালিয়ে গেলে নতুন শর্ত মেনে নেওয়া হয়েছে বলে ধরা হবে।</p>

      </div>
    </StubPage>
  );
}
