import type { Metadata } from "next";
import { Noto_Sans_Bengali, Noto_Serif_Bengali } from "next/font/google";
import "./globals.css";
import { Footer, Header } from "@/components/ui";
import { ToastHost } from "@/components/toast";
import { SITE_URL } from "@/lib/api";

const sans = Noto_Sans_Bengali({
  subsets: ["bengali", "latin"],
  weight: ["400", "500", "600", "700"],
  variable: "--font-sans",
  display: "swap",
});
const serif = Noto_Serif_Bengali({
  subsets: ["bengali", "latin"],
  weight: ["500", "600", "700", "800"],
  variable: "--font-serif",
  display: "swap",
});

export const metadata: Metadata = {
  metadataBase: new URL(SITE_URL),
  title: {
    default: "VaboBD.top — জানার জন্য, শেখার জন্য",
    template: "%s | VaboBD.top",
  },
  description:
    "বাংলায় টিপস, ট্রিকস, প্রযুক্তি, শিক্ষা আর প্রতিদিনের কাজের তথ্য — নিজে test করা, সহজ ভাষায়।",
  alternates: {
    canonical: "/",
    types: { "application/rss+xml": "/feed.xml" },
  },
  openGraph: {
    siteName: "VaboBD.top",
    locale: "bn_BD",
    type: "website",
  },
};

export default function RootLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="bn" className={`${sans.variable} ${serif.variable}`}>
      <body>
        <Header />
        {children}
        <Footer />
        <ToastHost />
      </body>
    </html>
  );
}
