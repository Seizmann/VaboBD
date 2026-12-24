import type { Metadata } from "next";
import { StubPage } from "@/components/ui";

export const metadata: Metadata = {
  title: "Earning Rules",
  description: "Vabna কী, valid view কীভাবে গোনা হয়, আর payout-এর নিয়ম।",
  alternates: { canonical: "/earning-rules" },
};

export default function Page() {
  return (
    <StubPage title="Earning Rules">
      <div className="legal-body">
        <p className="legal-updated">সর্বশেষ হালনাগাদ: ২৪ ডিসেম্বর ২০২৬</p>

        <div className="legal-callout"><p><b>তোমার প্রতিটা ভাবনার মূল্য আছে।</b> Trainer-দের post পড়া হলে Vabna জমে, আর Vabna টাকায় বদলে তোলা যায়। নিয়মগুলো এখানে পরিষ্কার করে দেওয়া আছে।</p></div>
        <h2>Vabna কী</h2>
        <p>Vabna (ভাবনা) VaboBD-র ভেতরের earning হিসাবের একক। এটা কোনো currency বা crypto নয়, এর বাইরে কোনো মূল্য নেই, আর এক user থেকে আরেক user-কে পাঠানো যায় না। Vabna শুধু payout-এর মাধ্যমে টাকায় বদলানো যায়।</p>
        <h2>কারা earning পায়</h2>
        <p>শুধু <b>Trainer</b> badge পাওয়া লেখকদের published post থেকে earning হয়। সাধারণ user post করতে পারে, কিন্তু earning-এর জন্য Trainer হতে হয়।</p>
        <h2>Valid view কী</h2>
        <ul>
          <li>Reader-কে post-এ অন্তত <b>৩০ সেকেন্ড</b> সক্রিয়ভাবে থাকতে হয় এবং scroll করতে হয়। Background tab-এ খুলে রাখলে গোনা হয় না।</li>
          <li>একই reader একই post-এর জন্য দিনে একবারই গোনা হয়।</li>
          <li>নিজের post নিজে পড়লে, admin পড়লে, বা bot-এর view গোনা হয় না।</li>
          <li>Reader চেনা হয় hashed পরিচয়ে; আসল IP সংরক্ষণ করা হয় না।</li>
        </ul>
        <h2>Rate</h2>
        <ul>
          <li>শুরুর rate: প্রতি <b>১,০০০ valid view-তে ৫০ Vabna</b>।</li>
          <li>শুরুর বিনিময় হার: <b>১০০ Vabna = ৳১০</b>। অর্থাৎ ১,০০০ valid view মানে প্রায় ৳৫।</li>
          <li>Rate admin বদলাতে পারে, তবে পরিবর্তন শুধু সামনের দিকে প্রযোজ্য হবে — আগের জমানো Vabna-র মূল্য কমানো হবে না। Rate কমানোর আগে আগাম জানানো হবে।</li>
          <li>Payout request করার মুহূর্তের rate-ই lock হয়ে যায়; পরে rate বদলালেও ওই payout বদলাবে না।</li>
        </ul>
        <h2>Hold আর reversal</h2>
        <ul>
          <li>নতুন earning <b>৩০ দিন</b> hold-এ থাকে, তারপর balance-এ যোগ হয়। এই সময়ে view যাচাই করা হয়।</li>
          <li>Post hide/delete হলে বা view invalid প্রমাণিত হলে সেই earning বাতিল (reverse) হতে পারে।</li>
        </ul>
        <h2>Payout</h2>
        <ul>
          <li>সর্বনিম্ন payout: bKash, Nagad বা Rocket-এ <b>৫,০০০ Vabna</b>; bank account-এ <b>১০,০০০ Vabna</b>।</li>
          <li>Payout manually process করা হয়। Request approve হওয়ার পর সাধারণত কয়েক কর্মদিবসের মধ্যে টাকা পাঠানো হয় এবং transaction ID জানানো হয়।</li>
          <li>ভুল নম্বর বা account বিবরণ দিলে টাকা ভুল জায়গায় গেলে তার দায় তোমার। Request করার আগে বিবরণ মিলিয়ে নাও।</li>
          <li>একবারে একটি payout request খোলা রাখা যায়।</li>
        </ul>
        <h2>Fraud</h2>
        <p>Fake view, bot, click farm, নিজের post নিজে বারবার পড়া, বা যেকোনো কৌশলে earning বাড়ানোর চেষ্টা ধরা পড়লে সংশ্লিষ্ট earning বাতিল হবে, জমানো Vabna বাজেয়াপ্ত (forfeit) হতে পারে, আর account ban হতে পারে।</p>
        <h2>Tax</h2>
        <p>Earning থেকে প্রযোজ্য tax দেওয়ার দায়িত্ব earner-এর নিজের।</p>
        <h2>পরিবর্তন</h2>
        <p>এই নিয়ম বদলালে এই page-এ তারিখসহ জানানো হবে। জমানো balance-এর ক্ষেত্রে আগের নিয়মই প্রযোজ্য থাকবে, fraud-এর ক্ষেত্র ছাড়া।</p>

      </div>
    </StubPage>
  );
}
