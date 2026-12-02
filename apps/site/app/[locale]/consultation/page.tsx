import { isLocale, LanguagePicker, PageHeading } from "@bita/ui";
import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { ConsultationForm } from "./consultation-form";

export const metadata: Metadata = {
  robots: { index: false, follow: false },
  referrer: "no-referrer",
};

const copy = {
  fa: {
    title: "مشاوره اولیه رایگان",
    status: "فرم مشاوره هنوز در دسترس نیست.",
    home: "بازگشت به خانه",
    portal: "پنل بیمار",
  },
  en: {
    title: "Free initial consultation",
    status: "The consultation form is not available yet.",
    home: "Back to home",
    portal: "Patient portal",
  },
};

export default async function Consultation({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  const text = copy[locale];

  return (
    <div className="page-frame">
      <header className="top-bar">
        <a className="focus-ring control" href={`/${locale}`}>{text.home}</a>
        <LanguagePicker locale={locale} path="/consultation" />
      </header>
      <main className="surface space-y-4">
        <PageHeading>{text.title}</PageHeading>
        {process.env.BITA_CONSULTATION_FIXTURE === "true"
          ? <ConsultationForm locale={locale} />
          : <p>{text.status}</p>}
        <a className="focus-ring control" href={`/${locale}/portal`}>{text.portal}</a>
      </main>
    </div>
  );
}
