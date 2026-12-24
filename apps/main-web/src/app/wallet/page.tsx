import type { Metadata } from "next";
import { WalletPage } from "@/components/wallet-page";

export const metadata: Metadata = {
  title: "আমার ভাবনা wallet",
  robots: { index: false },
};

export default function WalletRoute() {
  return (
    <main className="column page-main">
      <h1 className="page-title">আমার ভাবনা wallet</h1>
      <WalletPage />
    </main>
  );
}
