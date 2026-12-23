import type { Metadata } from "next";
import { fetchCategories } from "@/lib/api";
import { CategoryList, Section } from "@/components/ui";

export const metadata: Metadata = { title: "সব Category", alternates: { canonical: "/categories" } };

export default async function CategoriesPage() {
  const categories = await fetchCategories();
  return (
    <main className="column">
      <Section title="সব Category">
        <CategoryList categories={categories} twoCol />
      </Section>
    </main>
  );
}
