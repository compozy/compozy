import * as m from "@compozy/i18n/messages/site_meta";
import { BlogPage } from "@/components/blog/blog-page";
import { BlogIndexJsonLd } from "@/components/seo/structured-data";
import { allPosts } from "@/lib/blog";
import { type SitePageProps } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";
import { blogMetadata } from "./metadata";

export async function generateMetadata({ params }: SitePageProps) {
  return blogMetadata(siteLocale((await params).locale));
}

export default async function BlogIndexPage({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const posts = allPosts(locale).map(post => ({
    name: post.title,
    path: post.permalink,
    description: post.description,
  }));
  return (
    <>
      <BlogIndexJsonLd
        locale={locale}
        title={m.site_meta_blog({}, { locale })}
        description={m.site_meta_blog_summary({}, { locale })}
        posts={posts}
      />
      <BlogPage locale={locale} category={null} />
    </>
  );
}
