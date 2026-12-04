import { locales, type Locale } from "@bita/ui";
import type { Metadata } from "next";
import type { Section } from "./public-content";

type PublicPath = "" | Section;

export function siteOrigin() {
  return (process.env.BITA_PUBLIC_URL ?? process.env.BITA_PATIENT_ORIGIN ?? "http://bita.localhost:8080").replace(/\/$/, "");
}

// Each approved path covers both translations. The current content is a preview.
export const approvedPaths: ReadonlySet<PublicPath> = new Set<PublicPath>();

export function publicUrl(locale: Locale, path: PublicPath) {
  return `${siteOrigin()}/${locale}${path ? `/${path}` : ""}`;
}

export function publicAlternates(path: PublicPath) {
  return Object.fromEntries(locales.map((locale) => [locale, publicUrl(locale, path)]));
}

export function publicMetadata(locale: Locale, path: PublicPath, title: string, description: string): Metadata {
  const index = approvedPaths.has(path);
  const canonical = publicUrl(locale, path);
  return {
    title,
    description,
    robots: { index, follow: index },
    alternates: { canonical, languages: publicAlternates(path) },
    openGraph: { type: "website", title, description, url: canonical },
  };
}
