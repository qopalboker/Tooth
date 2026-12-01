import { isLocale, PageHeading } from "@bita/ui";
import { notFound } from "next/navigation";
import { StaffLogin } from "./staff-login";

export default async function LoginPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  const fa = locale === "fa";

  return (
    <main className="page-frame max-w-md">
      <header className="top-bar">
        <span className="font-semibold">{fa ? "بیتا اندودنتیکس" : "BITA Endodontics"}</span>
        <a className="control focus-ring" href={fa ? "/en/login" : "/fa/login"} lang={fa ? "en" : "fa"}>
          {fa ? "English" : "فارسی"}
        </a>
      </header>
      <section className="surface space-y-5">
        <PageHeading>{fa ? "ورود کارکنان" : "Staff sign in"}</PageHeading>
        <StaffLogin locale={locale} />
      </section>
    </main>
  );
}
