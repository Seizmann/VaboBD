import type { Metadata } from "next";
import { StubPage } from "@/components/ui";

export const metadata: Metadata = {
  title: "আমাদের সম্পর্কে",
  description: "VaboBD.top কী, Trainer কারা, আর Founding Trainer কী।",
  alternates: { canonical: "/about" },
};

export default function Page() {
  return (
    <StubPage title="আমাদের সম্পর্কে">
      <div className="legal-body">
        <p className="legal-updated">সর্বশেষ হালনাগাদ: ২৪ ডিসেম্বর ২০২৬</p>

        <p><b>VaboBD.top</b> বাংলায় জানার আর শেখার জায়গা। টিপস, ট্রিকস, প্রযুক্তি, শিক্ষা, চাকরি, সরকারি সেবা আর প্রতিদিনের কাজের তথ্য — সহজ বাংলায়, সাধারণ মানুষের লেখা।</p>
        <h2>কেন VaboBD</h2>
        <p>বাংলায় ভালো তথ্য খুঁজতে গেলে হয় ইংরেজি পড়তে হয়, নয়তো ছড়ানো-ছিটানো post ঘাঁটতে হয়। VaboBD সেই ফাঁকটা ভরতে চায়: যারা জানে, তারা লিখবে; যারা শিখতে চায়, তারা এক জায়গায় পাবে।</p>
        <h2>Trainer কারা</h2>
        <p>যারা নিয়মিত মানসম্মত লেখা দেন, তারা <b>Trainer</b> badge পান। Trainer-দের post থেকে <a href="/earning-rules">Vabna earning</a> হয় — পাঠক পড়লেই লেখকের জমে। আমাদের বিশ্বাস, ভালো লেখার মূল্য থাকা উচিত।</p>
        <h2>Founding Trainer</h2>
        <p>শুরুর দিকে যারা VaboBD গড়তে সাহায্য করবেন, সেই প্রথম Trainer-রা <b>Founding Trainer</b> হিসেবে বিশেষ badge পাবেন — এই পরিচয় স্থায়ী।</p>
        <h2>AI নিয়ে আমাদের অবস্থান</h2>
        <p>আমাদের official AI account থেকেও post হয়, প্রতিটায় AI label থাকে। বিস্তারিত <a href="/ai-policy">AI Policy</a>-তে পড়ো।</p>
        <h2>যোগাযোগ</h2>
        <p>প্রশ্ন, পরামর্শ বা অভিযোগ থাকলে <a href="/contact">যোগাযোগ page</a> থেকে লিখো।</p>

      </div>
    </StubPage>
  );
}
