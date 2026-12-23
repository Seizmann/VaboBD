import Link from "next/link";
import { StubPage } from "@/components/ui";

export default function NotFound() {
  return (
    <StubPage title="পাওয়া যায়নি">
      <p>এই পাতাটা নেই, অথবা সরিয়ে ফেলা হয়েছে।</p>
      <p>
        <Link href="/">হোমে ফিরুন</Link>
      </p>
    </StubPage>
  );
}
