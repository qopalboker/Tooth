import { isLocale, LanguagePicker, PageHeading } from "@bita/ui";
import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { connection } from "next/server";
import { readArCaptchaSiteKey } from "../captcha-site-key";
import { TestChallenge } from "./test-challenge";

export const metadata: Metadata = {
  robots: { index: false, follow: false },
  referrer: "no-referrer",
};

export default async function CaptchaCheckPage({ params }: { params: Promise<{ locale: string }> }) {
  await connection();
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  const key = await readArCaptchaSiteKey();
  const fa = locale === "fa";
  return <div className="page-frame max-w-xl">
    <header className="top-bar">
      <a className="control focus-ring" href={`/${locale}/consultation`}>
        {fa ? "بازگشت به فرم مشاوره" : "Back to consultation"}
      </a>
      <LanguagePicker locale={locale} path="/consultation/check" />
    </header>
    <main className="surface grid gap-4">
      <PageHeading>{fa ? "چالش آزمایشی ArCaptcha" : "ArCaptcha Test Challenge"}</PageHeading>
      {key ? <TestChallenge locale={locale} siteKey={key} />
        : <p role="status">{fa ? "چالش امنیتی در دسترس نیست." : "The security challenge is unavailable."}</p>}
    </main>
  </div>;
}
