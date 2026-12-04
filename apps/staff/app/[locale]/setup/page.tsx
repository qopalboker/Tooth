import { isLocale, LanguagePicker, PageHeading } from "@bita/ui";
import { notFound, redirect } from "next/navigation";
import { StaffLogout } from "../../staff-logout";
import { StaffPasswordForm, StaffProfileForm, type StaffProfile } from "../../staff-profile";
import { readStaffAPI, requireStaff } from "../../staff-session";

export default async function StaffSetup({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  const account = await requireStaff(locale, true);
  if (!account.password_change_required && !account.profile_required) redirect(`/${locale}`);
  const fa = locale === "fa";
  const profile = account.password_change_required ? null : await readStaffAPI<StaffProfile>(locale, "/staff/profile");
  return <main className="page-frame max-w-xl">
    <header className="top-bar">
      <span className="font-semibold">{fa ? "بیتا اندودنتیکس" : "BITA Endodontics"}</span>
      <LanguagePicker locale={locale} path="/setup" />
    </header>
    <section className="surface grid gap-5">
      <PageHeading>{account.password_change_required
        ? (fa ? "تغییر رمز عبور" : "Change your password")
        : (fa ? "تکمیل پروفایل کارکنان" : "Complete your staff profile")}</PageHeading>
      {account.password_change_required
        ? <StaffPasswordForm locale={locale} csrf={account.csrf_token} />
        : profile?.data
          ? <StaffProfileForm locale={locale} account={account} initial={profile.data} onboarding />
          : <p role="alert">{fa ? "بارگیری پروفایل ممکن نشد." : "Your profile could not be loaded."}</p>}
      <StaffLogout locale={locale} csrf={account.csrf_token} />
    </section>
  </main>;
}
