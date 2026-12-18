import type { Metadata } from "next";
import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { pageMetadata } from "@/features/landing/utils/page-metadata";

export function generateMetadata(): Promise<Metadata> {
  return pageMetadata("home", "/");
}

/** Demo: never render the marketing home. The proxy redirects first; this covers a direct render. */
export default async function LandingPage() {
  const jar = await cookies();
  const slug = jar.get("last_workspace_slug")?.value;
  if (jar.has("multica_logged_in") && slug) {
    redirect(`/${slug}/issues`);
  }
  redirect("/login");
}
