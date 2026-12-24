import type { Metadata } from "next";
import { EditProfile } from "@/components/edit-profile";

export const metadata: Metadata = {
  title: "Edit Profile",
  robots: { index: false },
};

export default function EditProfilePage() {
  return (
    <main className="column page-main">
      <h1 className="page-title">Edit Profile</h1>
      <EditProfile />
    </main>
  );
}
