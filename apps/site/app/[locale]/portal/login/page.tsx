import { isLocale, LanguagePicker, PageHeading } from "@bita/ui";
import { notFound } from "next/navigation";
import { PatientLogin } from "./patient-login";

export default async function LoginPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  const fa = locale === "fa";

  return (
    <main className="page-frame max-w-md">
      <header className="top-bar">
        <a className="focus-ring font-semibold" href={`/${locale}`}>{fa ? "بیتا اندودنتیکس" : "BITA Endodontics"}</a>
        <LanguagePicker locale={locale} path="/portal/login" />
      </header>
      <section className="surface space-y-5">
        <PageHeading>{fa ? "ورود به پنل بیمار" : "Patient sign in"}</PageHeading>
        <PatientLogin locale={locale} />
      </section>
    </main>
  );
}
