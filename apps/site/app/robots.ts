import type { MetadataRoute } from "next";
import { siteOrigin } from "./public-seo";

export const dynamic = "force-dynamic";

export default function robots(): MetadataRoute.Robots {
  return {
    // Let crawlers read the noindex directives on preview and private routes.
    rules: { userAgent: "*", allow: "/" },
    sitemap: `${siteOrigin()}/sitemap.xml`,
  };
}
