import type { Metadata } from "next";
import Link from "next/link";
import { TrainerApply } from "@/components/trainer-apply";

export const metadata: Metadata = {
  title: "Trainer হোন",
  description: "VaboBD Trainer হয়ে নিজের জানা জিনিস ভাগ করুন, valid view থেকে Vabna earning করুন।",
  robots: { index: false },
};

export default function Page() {
  return (
    <main className="column page-main">
      <h1 className="page-title">Trainer হোন</h1>
      <div className="box-pad">
        <div className="legal-body">
          <p>
            <b>তোমার প্রতিটা ভাবনার মূল্য আছে।</b> Trainer হলেন VaboBD-র স্বীকৃত
            লেখক — নিজের জানা জিনিস, নিজে test করা tips আর অভিজ্ঞতা সবার সঙ্গে
            ভাগ করেন। সাধারণ user post করতে পারে, কিন্তু earning-এর জন্য
            Trainer হতে হয়: শুধু Trainer badge পাওয়া লেখকদের published post
            থেকে earning হয়।
          </p>
          <h2>Earning কীভাবে হয়</h2>
          <ul>
            <li>
              Reader post-এ অন্তত <b>৩০ সেকেন্ড</b> সক্রিয়ভাবে থেকে scroll
              করলে সেটা valid view। Background tab-এ খুলে রাখলে গোনা হয় না।
            </li>
            <li>
              শুরুর rate: প্রতি <b>১,০০০ valid view-তে ৫০ Vabna</b>।
            </li>
            <li>
              শুরুর বিনিময় হার: <b>১০০ Vabna = ৳১০</b>। অর্থাৎ ১,০০০ valid
              view মানে প্রায় ৳৫।
            </li>
            <li>
              নতুন earning <b>৩০ দিন</b> hold-এ থাকে, তারপর balance-এ যোগ হয়।
            </li>
            <li>
              সর্বনিম্ন payout: bKash, Nagad বা Rocket-এ <b>৫,০০০ Vabna</b>;
              bank account-এ <b>১০,০০০ Vabna</b>।
            </li>
          </ul>
          <p>
            পুরো নিয়ম <Link href="/earning-rules">Earning Rules</Link> page-এ
            আছে। Fake view বা bot দিয়ে earning বাড়ানোর চেষ্টা ধরা পড়লে
            earning বাতিল ও account ban হতে পারে।
          </p>
          <h2>আবেদন করুন</h2>
          <p>
            কোন বিষয়ে, কেন লিখবেন — ছোট্ট করে জানান। নিজের একটা ভালো post
            নমুনা হিসেবে দিলে সিদ্ধান্ত নেওয়া সহজ হয়। আবেদন review করে
            সিদ্ধান্ত notification-এ জানানো হবে।
          </p>
        </div>
        <TrainerApply />
      </div>
    </main>
  );
}
