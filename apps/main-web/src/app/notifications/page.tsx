import type { Metadata } from "next";
import { NotificationsList } from "@/components/engagement";

export const metadata: Metadata = { title: "Notification", robots: { index: false } };

export default function NotificationsPage() {
  return (
    <main className="column page-main">
      <h1 className="page-title">Notification</h1>
      <NotificationsList />
    </main>
  );
}
