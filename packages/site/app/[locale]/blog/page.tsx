import { siteLocale } from "@/lib/site-route";
import { type SitePageProps } from "@/lib/site-locale";
import { BlogPage } from "@/components/blog/blog-page";
import { blogMetadata } from "./metadata";

export async function generateMetadata({ params }: SitePageProps) {
  return blogMetadata(siteLocale((await params).locale));
}

export default async function BlogIndexPage({ params }: SitePageProps) {
  return <BlogPage locale={siteLocale((await params).locale)} category={null} />;
}
