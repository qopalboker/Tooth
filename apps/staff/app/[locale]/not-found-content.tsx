"use client";

import { PageNotFound } from "@bita/ui";
import { useParams } from "next/navigation";

export function NotFoundContent() {
  const { locale } = useParams<{ locale: string }>();
  return <PageNotFound locale={locale === "fa" ? "fa" : "en"} />;
}
