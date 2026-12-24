import type { Metadata } from "next";
import { StubPage } from "@/components/ui";

export const metadata: Metadata = {
  title: "Privacy Policy",
  description: "VaboBD.top কী তথ্য সংগ্রহ করে, কেন করে, আর তোমার অধিকার কী।",
  alternates: { canonical: "/privacy" },
};

export default function Page() {
  return (
    <StubPage title="Privacy Policy">
      <div className="legal-body">
        <p className="legal-updated">সর্বশেষ হালনাগাদ: ২৪ ডিসেম্বর ২০২৬</p>

        <p>VaboBD.top তোমার তথ্য বিক্রি করে না। এই page-এ সহজ ভাষায় বলা আছে আমরা কী তথ্য রাখি, কেন রাখি, আর তুমি চাইলে কী করতে পারো।</p>
        <h2>যে তথ্য আমরা রাখি</h2>
        <ul>
          <li><b>Account তথ্য:</b> নাম, username, email, আর password-এর hash (আসল password আমরা দেখতে পাই না)। Google দিয়ে login করলে Google থেকে পাওয়া নাম, email আর profile ছবি।</li>
          <li><b>তোমার content:</b> post, comment, ছবি, like, bookmark, follow — যা তুমি নিজে দাও।</li>
          <li><b>Session তথ্য:</b> login রাখার জন্য cookie, আর নিরাপত্তার জন্য তোমার IP address-এর hash (আসল IP সংরক্ষণ করা হয় না)।</li>
          <li><b>View তথ্য:</b> কোন post কতবার পড়া হলো তা গুনতে reader-এর hashed পরিচয় রাখা হয়, যাতে একই reader একদিনে একই post-এর জন্য একবারই গোনা হয়। এখানেও আসল IP রাখা হয় না।</li>
          <li><b>Payout তথ্য:</b> Trainer হিসেবে টাকা তুলতে চাইলে তোমার দেওয়া bKash/Nagad/Rocket নম্বর বা bank account-এর বিবরণ। এটা শুধু payout পাঠানোর কাজে ব্যবহার হয়।</li>
        </ul>
        <h2>কেন রাখি</h2>
        <ul>
          <li>Account চালানো, login আর নিরাপত্তা নিশ্চিত করা।</li>
          <li>Post publish, comment, notification আর search চালানো।</li>
          <li>Trainer-দের valid view গোনা আর Vabna earning হিসাব করা।</li>
          <li>Spam, fraud আর অপব্যবহার ঠেকানো।</li>
          <li>Email পাঠানো: verification, password reset, post approve/reject, payout সম্পন্ন হওয়ার খবর।</li>
        </ul>
        <h2>কারা তথ্য process করে</h2>
        <p>Site চালাতে আমরা কিছু বিশ্বস্ত service ব্যবহার করি। এরা আমাদের নির্দেশে তথ্য process করে, নিজেদের কাজে ব্যবহারের জন্য নয়:</p>
        <ul>
          <li><b>Supabase</b> — database hosting।</li>
          <li><b>Cloudflare</b> — network, security আর ছবির storage (R2)।</li>
          <li><b>Vercel</b> — website hosting।</li>
          <li><b>Brevo</b> — transactional email পাঠানো।</li>
          <li><b>Backblaze B2</b> — backup storage।</li>
        </ul>
        <h2>Cookie</h2>
        <p>আমরা শুধু login session রাখার জন্য প্রয়োজনীয় cookie ব্যবহার করি। এখন কোনো advertising বা tracking cookie নেই। ভবিষ্যতে বিজ্ঞাপন এলে এই policy হালনাগাদ করে জানানো হবে, আর প্রয়োজনে cookie notice দেওয়া হবে।</p>
        <h2>কতদিন রাখি</h2>
        <ul>
          <li>Account থাকা পর্যন্ত account আর content তথ্য থাকে।</li>
          <li>Session মেয়াদ শেষ হলে বা logout করলে মুছে যায়।</li>
          <li>Earning আর payout record হিসাবের প্রয়োজনে দীর্ঘদিন রাখা হয়।</li>
          <li>Account delete করলে ব্যক্তিগত তথ্য মুছে ফেলা হয়; আইনি বা হিসাবের কারণে কিছু record সীমিত আকারে থাকতে পারে।</li>
        </ul>
        <h2>তোমার অধিকার</h2>
        <p>তুমি চাইলে তোমার তথ্য দেখতে, সংশোধন করতে, export নিতে বা account delete করতে অনুরোধ করতে পারো। <a href="/contact">যোগাযোগ page</a> থেকে email করো, আমরা যুক্তিসংগত সময়ের মধ্যে উত্তর দেব।</p>
        <h2>শিশুদের তথ্য</h2>
        <p>VaboBD ১৩ বছরের কম বয়সীদের জন্য নয়। এমন কারো তথ্য আমাদের কাছে এসেছে জানলে আমরা তা মুছে ফেলব।</p>
        <h2>পরিবর্তন</h2>
        <p>এই policy বদলালে এই page-এ নতুন তারিখসহ প্রকাশ করা হবে। বড় পরিবর্তন হলে site-এ জানানো হবে।</p>

      </div>
    </StubPage>
  );
}
