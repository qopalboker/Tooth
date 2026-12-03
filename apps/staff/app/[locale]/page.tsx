import { isLocale } from "@bita/ui";
import { notFound } from "next/navigation";
import { StaffDashboard } from "../staff-dashboard";
import { StaffDirectory } from "../staff-directory";
import { StaffScreen } from "../staff-screen";
import { readStaffAPI, requireStaff, type StaffPatientPage } from "../staff-session";

export default async function Dashboard({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  const account = await requireStaff(locale);
  const directory = account.capabilities.includes("patient.read.base")
    ? await readStaffAPI<StaffPatientPage>(locale, "/staff/patients")
    : null;

  return <StaffScreen locale={locale} account={account} tab="dashboard">
    <StaffDashboard locale={locale} account={account} />
    {directory?.data && <StaffDirectory locale={locale} initial={directory.data} />}
    {directory && !directory.data && <p role="alert">
      {locale === "fa" ? "فهرست بیماران در دسترس نیست." : "The patient directory is unavailable."}
    </p>}
  </StaffScreen>;
}
