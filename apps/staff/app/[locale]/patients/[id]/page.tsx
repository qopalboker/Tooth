import { isLocale } from "@bita/ui";
import { notFound } from "next/navigation";
import { StaffScreen } from "../../../staff-screen";
import { readStaffAPI, requireStaff, type StaffPatient } from "../../../staff-session";

export default async function PatientRecord({ params }: { params: Promise<{ locale: string; id: string }> }) {
  const { locale, id } = await params;
  if (!isLocale(locale) || !/^[a-f0-9-]{36}$/.test(id)) notFound();
  const account = await requireStaff(locale);
  const result = await readStaffAPI<StaffPatient>(locale, `/staff/patients/${id}`);
  if (result.status === 403 || result.status === 404) notFound();
  if (!result.data) throw new Error("Patient record unavailable");
  const patient = result.data;
  const fa = locale === "fa";

  return <StaffScreen locale={locale} account={account} tab="dashboard">
    <section className="grid gap-2">
      <h2 className="text-xl font-semibold">{patient.first_name} {patient.last_name}</h2>
      <p><bdi dir="ltr">{patient.mobile}</bdi></p>
      <p>{patient.blocked ? (fa ? "مسدود" : "Blocked") : (fa ? "فعال" : "Active")}</p>
    </section>
  </StaffScreen>;
}
