import { isLocale, LanguagePicker, PageHeading } from "@bita/ui";
import { readPanelAPI } from "@bita/ui/server-api";
import type { Metadata } from "next";
import { connection } from "next/server";
import { notFound } from "next/navigation";
import { ConsultationForm } from "./consultation-form";
import { readArCaptchaSiteKey } from "./captcha-site-key";

export const metadata: Metadata = {
  robots: { index: false, follow: false },
  referrer: "no-referrer",
};

const copy = {
  fa: {
    title: "مشاوره اولیه رایگان",
    home: "بازگشت به خانه",
    portal: "پنل بیمار",
  },
  en: {
    title: "Free initial consultation",
    home: "Back to home",
    portal: "Patient portal",
  },
};

export default async function Consultation({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  await connection();
  const [captchaSiteKey, mockCaptcha] = await Promise.all([
    readArCaptchaSiteKey(),
    readPanelAPI<{ status: string }>("/public/development-captcha", process.env.BITA_PATIENT_ORIGIN ?? "", "")
      .then((result) => result.data?.status === "development").catch(() => false),
  ]);
  const text = copy[locale];

  return (
    <div className="page-frame">
      <header className="top-bar">
        <a className="focus-ring control" href={`/${locale}`}>{text.home}</a>
        <LanguagePicker locale={locale} path="/consultation" />
      </header>
      <main className="surface space-y-4">
        <PageHeading>{text.title}</PageHeading>
        <ConsultationForm locale={locale} captchaSiteKey={captchaSiteKey} mockCaptcha={mockCaptcha} />
        <a className="focus-ring control" href={`/${locale}/portal`}>{text.portal}</a>
      </main>
    </div>
  );
}
