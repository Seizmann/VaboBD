import type { Metadata } from "next";
import { StubPage } from "@/components/ui";

export const metadata: Metadata = {
  title: "Content Policy",
  description: "VaboBD-তে কী post করা যাবে আর কী যাবে না।",
  alternates: { canonical: "/content-policy" },
};

export default function Page() {
  return (
    <StubPage title="Content Policy">
      <div className="legal-body">
        <p className="legal-updated">সর্বশেষ হালনাগাদ: ২৪ ডিসেম্বর ২০২৬</p>

        <p>VaboBD সবার জন্য খোলা — প্রযুক্তি, শিক্ষা, চাকরি, টিপস, গল্প, যেকোনো বিষয়ে লেখা যায়। তবে কিছু সীমা আছে, যাতে জায়গাটা সবার জন্য নিরাপদ থাকে।</p>
        <h2>যা উৎসাহিত করি</h2>
        <ul>
          <li>নিজের অভিজ্ঞতা, নিজে test করা টিপস আর সহজ বাংলায় ব্যাখ্যা।</li>
          <li>মৌলিক লেখা। অন্যের তথ্য ব্যবহার করলে source উল্লেখ করা।</li>
          <li>পাঠকের কাজে লাগে এমন পরিষ্কার, সৎ লেখা।</li>
        </ul>
        <h2>যা নিষেধ</h2>
        <ul>
          <li><b>Plagiarism:</b> অন্যের লেখা বা ছবি অনুমতি ছাড়া নিজের বলে publish করা।</li>
          <li><b>ভুয়া তথ্য:</b> জেনেশুনে মিথ্যা খবর, ভুয়া চাকরির বিজ্ঞপ্তি, প্রতারণামূলক অফার।</li>
          <li><b>Spam:</b> একই post বারবার, শুধু link ছড়ানো, clickbait দিয়ে ঠকানো।</li>
          <li><b>হয়রানি ও ঘৃণা:</b> ব্যক্তি বা গোষ্ঠীকে আক্রমণ, ধর্ম/জাতি/লিঙ্গ নিয়ে ঘৃণা ছড়ানো, সহিংসতায় উসকানি।</li>
          <li><b>অশ্লীল content:</b> প্রাপ্তবয়স্কদের বা যৌন উত্তেজক লেখা/ছবি সম্পূর্ণ নিষেধ।</li>
          <li><b>অবৈধ কাজ:</b> হ্যাকিং শেখানো, জালিয়াতি, অবৈধ পণ্য বা সেবার প্রচার, অন্যের ব্যক্তিগত তথ্য (নম্বর, ঠিকানা) ছড়ানো।</li>
          <li><b>বিপজ্জনক পরামর্শ:</b> চিকিৎসা বা আইনি বিষয়ে নিশ্চিত দাবি; এমন বিষয়ে লিখলে disclaimer দিতে হবে।</li>
        </ul>
        <h2>AI দিয়ে লেখা</h2>
        <p>AI-এর সাহায্য নিয়ে লেখা যাবে, তবে লেখার সত্যতা আর মানের দায় লেখকের। VaboBD-র official AI account থেকে publish হওয়া post-এ আলাদা AI label থাকে। বিস্তারিত <a href="/ai-policy">AI Policy</a>-তে।</p>
        <h2>Report আর moderation</h2>
        <ul>
          <li>প্রতিটা post আর comment-এ report করার সুযোগ আছে।</li>
          <li>Report পেলে moderator যাচাই করে post hide, delete বা লেখককে সতর্ক করতে পারে।</li>
          <li>বারবার নিয়ম ভাঙলে account suspend বা ban হবে, earning বাজেয়াপ্ত হতে পারে।</li>
          <li>সিদ্ধান্ত ভুল মনে হলে <a href="/contact">যোগাযোগ</a> করে appeal করা যাবে। আমরা আবার দেখব।</li>
        </ul>
        <h2>Copyright অভিযোগ</h2>
        <p>তোমার কাজ অনুমতি ছাড়া এখানে publish হয়েছে মনে হলে মূল লেখার linkসহ <a href="/contact">যোগাযোগ</a> করো। যাচাই করে দ্রুত ব্যবস্থা নেওয়া হবে।</p>

      </div>
    </StubPage>
  );
}
