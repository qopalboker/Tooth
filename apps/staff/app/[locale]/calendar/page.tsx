import { isLocale } from "@bita/ui";
import { notFound } from "next/navigation";
import { StaffScreen } from "../../staff-screen";
import { requireStaff } from "../../staff-session";

export default async function Calendar({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  const account = await requireStaff(locale);

  return <StaffScreen locale={locale} account={account} tab="requests">
    <h2 className="text-xl font-semibold">{locale === "fa" ? "تقویم نوبت‌های مراجعه" : "Appointment calendar"}</h2>
    <p>{locale === "fa" ? "نوبتی برای نمایش وجود ندارد." : "There are no appointments to display."}</p>
  </StaffScreen>;
}
