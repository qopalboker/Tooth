import { isLocale } from "@bita/ui";
import { notFound } from "next/navigation";
import { PatientAccountState, type AccountState } from "../../../patient-account-state";
import { PatientTimeline, type PatientTimelineData } from "../../../patient-timeline";
import { StaffScreen } from "../../../staff-screen";
import { readStaffAPI, requireStaff, type StaffPatient } from "../../../staff-session";

export default async function PatientRecord({ params }: { params: Promise<{ locale: string; id: string }> }) {
  const { locale, id } = await params;
  if (!isLocale(locale) || !/^[a-f0-9-]{36}$/.test(id)) notFound();
  const account = await requireStaff(locale);
  const root = `/staff/patients/${id}`;
  const state = await readStaffAPI<AccountState>(locale, `${root}/account-state`);
  if (state.status === 403 || state.status === 404) notFound();
  if (!state.data) throw new Error("Patient account state unavailable");
  const readBase = account.capabilities.includes("patient.read.base");
  const patient = readBase ? await readStaffAPI<StaffPatient>(locale, root) : null;
  const timeline = readBase ? await readStaffAPI<PatientTimelineData>(locale, `${root}/timeline`) : null;
  const fa = locale === "fa";

  return <StaffScreen locale={locale} account={account} tab="dashboard">
    {patient?.data && <section className="grid gap-2">
      <h2 className="text-xl font-semibold">{patient.data.first_name} {patient.data.last_name}</h2>
      <p><bdi dir="ltr">{patient.data.mobile}</bdi></p>
    </section>}
    {patient && !patient.data && <p role="alert">{fa ? "اطلاعات پایه در دسترس نیست." : "Patient details are unavailable."}</p>}
    {account.capabilities.includes("patient.block") && <PatientAccountState locale={locale} initial={state.data} csrf={account.csrf_token} />}
    {timeline?.data && <PatientTimeline locale={locale} data={timeline.data} />}
    {timeline && !timeline.data && <p role="alert">{fa ? "سابقه اقدامات در دسترس نیست." : "Activity history is unavailable."}</p>}
  </StaffScreen>;
}
