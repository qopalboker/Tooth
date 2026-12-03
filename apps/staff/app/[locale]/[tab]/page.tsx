import { isLocale, tabs, type Tab } from "@bita/ui";
import { notFound } from "next/navigation";
import { BankDirectory, type Bank } from "../../bank-directory";
import { ManualAppointment, StaffAppointmentWorkflow, type ManualDoctor, type StaffAppointment, type StaffAppointmentChange } from "../../appointment-workflow";
import { BookingQueue, type BookingReview } from "../../booking-queue";
import { ClinicScheduleForm, type ClinicSchedule } from "../../clinic-schedule";
import { PaymentReviews, type PaymentReviewPage } from "../../payment-reviews";
import { ConversationAssignment } from "../../conversation-assignment";
import { StaffChat, StaffChatUnavailable } from "../../staff-chat";
import { StaffLogout } from "../../staff-logout";
import { StaffScreen } from "../../staff-screen";
import { readStaffAPI, requireStaff, type StaffPatient } from "../../staff-session";

const subpages = tabs.filter((tab) => tab !== "dashboard");
function isSubpage(value: string): value is Tab {
  return subpages.some((tab) => tab === value);
}

export const dynamicParams = false;
export function generateStaticParams() {
  return subpages.map((tab) => ({ tab }));
}

export default async function PanelPage({ params, searchParams }: {
  params: Promise<{ locale: string; tab: string }>;
  searchParams: Promise<{ payment_before?: string; patient?: string }>;
}) {
  const { locale, tab } = await params;
  if (!isLocale(locale) || !isSubpage(tab)) notFound();
  const account = await requireStaff(locale);
  const fa = locale === "fa";
  const canEditSchedule = tab === "settings" && account.capabilities.includes("calendar.manage");
  const canEditBanks = tab === "settings" && account.capabilities.includes("bank.manage");
  const canReadQueue = tab === "requests" &&
    (account.capabilities.includes("visit.mark") || account.capabilities.includes("request.manage"));
  const canReviewPayments = tab === "requests" && account.capabilities.includes("request.manage");
  const query = canReviewPayments ? await searchParams : null;
  const cursor = query?.payment_before;
  const manualID = typeof query?.patient === "string" && /^[a-f0-9-]{36}$/.test(query.patient) ? query.patient : "";
  const paymentPage = typeof cursor === "string" && /^[a-f0-9-]{36}$/.test(cursor) ? `?before=${cursor}` : "";
  const [schedule, banks, queue, reviews, appointments, changes, manualPatient, doctors] = await Promise.all([
    canEditSchedule ? readStaffAPI<ClinicSchedule>(locale, "/staff/calendar/schedule") : null,
    canEditBanks ? readStaffAPI<Bank[]>(locale, "/staff/settings/banks") : null,
    canReadQueue ? readStaffAPI<BookingReview[]>(locale, "/staff/appointment-requests") : null,
    canReviewPayments ? readStaffAPI<PaymentReviewPage>(locale, `/staff/payment-reviews${paymentPage}`) : null,
    canReviewPayments ? readStaffAPI<StaffAppointment[]>(locale, "/staff/appointments") : null,
    canReviewPayments ? readStaffAPI<StaffAppointmentChange[]>(locale, "/staff/appointment-changes") : null,
    manualID ? readStaffAPI<StaffPatient>(locale, `/staff/patients/${manualID}`) : null,
    manualID ? readStaffAPI<ManualDoctor[]>(locale, "/staff/appointment-doctors") : null,
  ]);

  return <StaffScreen locale={locale} account={account} tab={tab}>
    {tab === "chat" && (account.capabilities.includes("conversation.read")
      ? <StaffChat locale={locale} csrf={account.csrf_token} canClose={account.capabilities.includes("conversation.close")} />
      : <div className="space-y-4">
        <StaffChatUnavailable locale={locale} />
        {account.capabilities.includes("conversation.assign") && <ConversationAssignment locale={locale} csrf={account.csrf_token} />}
      </div>)}
    {tab === "requests" && (queue?.data ? <BookingQueue locale={locale} items={queue.data} csrf={canReviewPayments ? account.csrf_token : undefined} />
      : <p>{canReadQueue
        ? (fa ? "بارگیری درخواست‌ها ممکن نشد." : "Requests could not be loaded.")
        : (fa ? "صف درخواست‌ها برای حساب شما در دسترس نیست." : "The request queue is unavailable for your account.")}</p>)}
    {manualPatient?.data && doctors?.data && !manualPatient.data.blocked && <ManualAppointment locale={locale}
      csrf={account.csrf_token} patient={manualPatient.data} doctors={doctors.data} />}
    {canReviewPayments && (appointments?.data && changes?.data
      ? <StaffAppointmentWorkflow locale={locale} csrf={account.csrf_token} appointments={appointments.data} changes={changes.data} />
      : <p role="alert">{fa ? "بارگیری نوبت‌ها و تغییرات ممکن نشد." : "Appointments and changes could not be loaded."}</p>)}
    {canReviewPayments && (reviews?.data
      ? <PaymentReviews locale={locale} page={reviews.data} csrf={account.csrf_token} />
      : <p role="alert">{fa ? "بارگیری پرداخت‌ها ممکن نشد." : "Payments could not be loaded."}</p>)}
    {tab === "settings" && <div className="grid gap-6">
      {canEditSchedule && (schedule?.data
        ? <ClinicScheduleForm locale={locale} csrf={account.csrf_token} initial={schedule.data} />
        : <p role="alert">{fa ? "بارگیری برنامه کاری ممکن نشد." : "The clinic schedule could not be loaded."}</p>)}
      {canEditBanks && (banks?.data
        ? <BankDirectory locale={locale} csrf={account.csrf_token} initial={banks.data} />
        : <p role="alert">{fa ? "بارگیری فهرست بانک‌ها ممکن نشد." : "The bank directory could not be loaded."}</p>)}
      <StaffLogout locale={locale} csrf={account.csrf_token} />
    </div>}
  </StaffScreen>;
}
