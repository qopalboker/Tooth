import { isLocale, LanguagePicker, PageHeading } from "@bita/ui";
import { readPanelAPI } from "@bita/ui/server-api";
import { connection } from "next/server";
import { staffRoleName, type StaffRole } from "../../staff-screen";
import { notFound } from "next/navigation";
import { StaffLogin } from "./staff-login";

export default async function LoginPage({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  const fa = locale === "fa";
  await connection();
  const access = await readPanelAPI<{ username: string; password: string; role: StaffRole }[]>(
    "/staff/development-access", process.env.BITA_STAFF_ORIGIN ?? "", "",
  ).then((result) => result.data).catch(() => null);

  return (
    <main className="page-frame max-w-md">
      <header className="top-bar">
        <span className="font-semibold">{fa ? "بیتا اندودنتیکس" : "BITA Endodontics"}</span>
        <LanguagePicker locale={locale} path="/login" />
      </header>
      <section className="surface space-y-5">
        <PageHeading>{fa ? "ورود کارکنان" : "Staff sign in"}</PageHeading>
        <StaffLogin locale={locale} />
      </section>
      {access && <section className="surface grid gap-3" aria-labelledby="development-access">
        <h2 className="text-xl font-semibold" id="development-access">Development Access</h2>
        <p>{fa ? "با مشخصات اولیه حساب‌های ساختگی وارد شوید. سوپرادمین در اولین ورود رمز را تغییر می‌دهد." :
          "Sign in with these initial demo credentials. The superadmin changes their password at first sign-in."}</p>
        <ul className="grid gap-2">
          {access.map((item) => <li className="grid gap-1 rounded-lg border border-border p-3" key={item.role}>
            <strong>{staffRoleName(locale, item.role)}</strong>
            <bdi className="break-all font-mono">{item.username} / {item.password}</bdi>
          </li>)}
        </ul>
      </section>}
    </main>
  );
}
