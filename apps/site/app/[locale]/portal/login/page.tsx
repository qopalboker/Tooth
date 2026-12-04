import { isLocale, LanguagePicker, PageHeading } from "@bita/ui";
import { readPanelAPI } from "@bita/ui/server-api";
import { connection } from "next/server";
import { notFound } from "next/navigation";
import { PatientLogin } from "./patient-login";

export default async function LoginPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  const fa = locale === "fa";
  await connection();
  const access = await readPanelAPI<{ mobile: string; otp: string }>(
    "/public/development-access", process.env.BITA_PATIENT_ORIGIN ?? "", "",
  ).then((result) => result.data).catch(() => null);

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
      {access && <section className="surface grid gap-3" aria-labelledby="development-access">
        <h2 className="text-xl font-semibold" id="development-access">Development Access</h2>
        <p>{fa ? "شماره ساختگی را وارد کنید، درخواست کد بدهید و کد آزمایشی را وارد کنید." :
          "Enter the demo mobile number, request a code, and enter the mock code."}</p>
        <dl className="grid gap-2">
          <dt>{fa ? "شماره بیمار آزمایشی" : "Demo patient mobile"}</dt>
          <dd><bdi className="font-mono">{access.mobile}</bdi></dd>
          <dt>{fa ? "کد آزمایشی" : "Mock OTP"}</dt>
          <dd><bdi className="font-mono">{access.otp}</bdi></dd>
        </dl>
      </section>}
    </main>
  );
}
