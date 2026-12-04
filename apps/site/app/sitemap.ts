import { locales } from "@bita/ui";
import type { MetadataRoute } from "next";
import { approvedPaths, publicAlternates, publicUrl } from "./public-seo";

export const dynamic = "force-dynamic";

export default function sitemap(): MetadataRoute.Sitemap {
  return [...approvedPaths].flatMap((path) => locales.map((locale) => ({
    url: publicUrl(locale, path),
    alternates: { languages: publicAlternates(path) },
  })));
}
