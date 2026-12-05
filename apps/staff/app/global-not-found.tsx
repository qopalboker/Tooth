import { PageNotFound } from "@bita/ui";
import { headers } from "next/headers";
import "./globals.css";

export default async function GlobalNotFound() {
  const locale = (await headers()).get("x-bita-route-locale") === "fa" ? "fa" : "en";
  return (
    <html lang={locale} dir={locale === "fa" ? "rtl" : "ltr"}>
      <body><PageNotFound locale={locale} /></body>
    </html>
  );
}
