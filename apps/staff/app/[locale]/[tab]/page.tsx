import { isLocale, NoShowFollowUps, RequestHistoryFilters, requestDateFilters, tabs, type NoShowPage, type RequestPage, type Tab } from "@bita/ui";
import { notFound } from "next/navigation";
import { ArCaptchaSettings, type ArCaptchaStatus } from "../../arcaptcha-settings";
import { BankDirectory, type Bank } from "../../bank-directory";
import { ManualAppointment, StaffAppointmentWorkflow, type ManualDoctor, type StaffAppointment, type StaffAppointmentChange } from "../../appointment-workflow";
import { BookingQueue, type BookingReview } from "../../booking-queue";
import { ClinicScheduleForm, type ClinicSchedule } from "../../clinic-schedule";
import { PaymentGatewaySettings, type GatewaySettings } from "../../payment-gateway-settings";
import { PaymentReviews, type PaymentReviewPage } from "../../payment-reviews";
import { ConversationAssignment } from "../../conversation-assignment";
import { StaffChat, StaffChatUnavailable } from "../../staff-chat";
import { StaffAccounts, type StaffAccountPage } from "../../staff-accounts";
import { StaffProfileForm, type StaffProfile } from "../../staff-profile";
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
  searchParams: Promise<{
    payment_before?: string; patient?: string; focus?: string; type?: string; staff_q?: string; staff_after?: string;
    staff_role?: string; staff_status?: string; staff_profile?: string;
    no_show_all?: string; no_show_before?: string;
    from?: string; through?: string; q?: string; change_status?: string; booking_cursor?: string; change_cursor?: string; appointment_cursor?: string;
  }>;
}) {
  const { locale, tab } = await params;
  if (!isLocale(locale) || !isSubpage(tab)) notFound();
  const account = await requireStaff(locale);
  const fa = locale === "fa";
  const canEditSchedule = tab === "settings" && account.capabilities.includes("calendar.manage");
  const canEditGateway = tab === "settings" && account.capabilities.includes("payment.settings.manage");
  const canEditCaptcha = tab === "settings" && account.capabilities.includes("arcaptcha.settings.manage");
  const canEditBanks = tab === "settings" && account.capabilities.includes("bank.manage");
  const canEditAccounts = tab === "settings" && account.capabilities.includes("staff.manage");
  const canManageAppointments = tab === "requests" && account.capabilities.includes("appointment.manage");
  const canBookManually = tab === "requests" && account.capabilities.includes("request.manage");
  const filters = await searchParams;
  const query = canManageAppointments ? filters : null;
  const staffQuery = typeof filters.staff_q === "string" ? filters.staff_q.trim().slice(0, 120) : "";
  const staffAfter = typeof filters.staff_after === "string" ? filters.staff_after : "";
  const staffFilters = {
    staff_role: typeof filters.staff_role === "string" ? filters.staff_role : "",
    staff_status: typeof filters.staff_status === "string" ? filters.staff_status : "",
    staff_profile: typeof filters.staff_profile === "string" ? filters.staff_profile : "",
  };
  const cursor = query?.payment_before;
  const manualID = canBookManually && typeof query?.patient === "string" && /^[a-f0-9-]{36}$/.test(query.patient) ? query.patient : "";
  const paymentPage = typeof cursor === "string" && /^[a-f0-9-]{36}$/.test(cursor) ? `?before=${cursor}` : "";
  const noShowAll = query?.no_show_all === "1";
  const noShowBefore = typeof query?.no_show_before === "string" && /^[a-f0-9-]{36}$/.test(query.no_show_before) ? query.no_show_before : "";
  const dates = requestDateFilters(filters);
  const queueSearch = typeof filters.q === "string" ? filters.q.trim().slice(0, 120) : "";
  const changeStatuses = fa
    ? { pending_review: "در انتظار بررسی", needs_alternative: "نیازمند زمان جایگزین", approved: "تأییدشده", rejected: "ردشده", cancelled: "لغوشده" }
    : { pending_review: "Awaiting review", needs_alternative: "Another time needed", approved: "Approved", rejected: "Declined", cancelled: "Cancelled" };
  const changeStatus = typeof filters.change_status === "string" && Object.hasOwn(changeStatuses, filters.change_status) ? filters.change_status : "";
  const requestCursor = (value: unknown) => typeof value === "string" && /^[a-f0-9-]{36}$/.test(value) ? value : "";
  const bookingCursor = requestCursor(filters.booking_cursor);
  const changeCursor = requestCursor(filters.change_cursor);
  const appointmentCursor = requestCursor(filters.appointment_cursor);
  const requestPath = `/${locale}/requests`;
  const pageQuery = { ...dates, q: queueSearch, change_status: changeStatus, booking_cursor: bookingCursor,
    change_cursor: changeCursor, appointment_cursor: appointmentCursor };
  const [schedule, banks, gateway, captcha, queue, reviews, appointments, changes, manualPatient, doctors, accounts, noShows, profile] = await Promise.all([
    canEditSchedule ? readStaffAPI<ClinicSchedule>(locale, "/staff/calendar/schedule") : null,
    canEditBanks ? readStaffAPI<Bank[]>(locale, "/staff/settings/banks") : null,
    canEditGateway ? readStaffAPI<GatewaySettings>(locale, "/staff/settings/payment-gateways/zibal") : null,
    canEditCaptcha ? readStaffAPI<ArCaptchaStatus>(locale, "/staff/settings/arcaptcha") : null,
    canManageAppointments ? readStaffAPI<RequestPage<BookingReview>>(locale, `/staff/appointment-requests/queue?${new URLSearchParams({
      ...dates, q: queueSearch, cursor: bookingCursor,
    })}`) : null,
    canManageAppointments ? readStaffAPI<PaymentReviewPage>(locale, `/staff/payment-reviews${paymentPage}`) : null,
    canManageAppointments ? readStaffAPI<RequestPage<StaffAppointment>>(locale, `/staff/appointments/history?${new URLSearchParams({
      ...dates, cursor: appointmentCursor,
    })}`) : null,
    canManageAppointments ? readStaffAPI<RequestPage<StaffAppointmentChange>>(locale, `/staff/appointment-changes/history?${new URLSearchParams({
      ...dates, status: changeStatus, cursor: changeCursor,
    })}`) : null,
    manualID ? readStaffAPI<StaffPatient>(locale, `/staff/patients/${manualID}`) : null,
    manualID ? readStaffAPI<ManualDoctor[]>(locale, "/staff/appointment-doctors") : null,
    canEditAccounts ? readStaffAPI<StaffAccountPage>(locale, `/staff/accounts?${new URLSearchParams({ q: staffQuery, after: staffAfter, role: staffFilters.staff_role, status: staffFilters.staff_status, profile: staffFilters.staff_profile })}`) : null,
    canManageAppointments ? readStaffAPI<NoShowPage>(locale, `/staff/no-show-followups?pending=${!noShowAll}&before=${noShowBefore}`) : null,
    tab === "settings" ? readStaffAPI<StaffProfile>(locale, "/staff/profile") : null,
  ]);

  const focus = typeof query?.focus === "string" && /^[a-f0-9-]{36}$/.test(query.focus) ? query.focus : "";
  const type = query?.type;
  const targetInList = queue?.data?.items.some((item) => item.appointment_request_id === focus)
    || changes?.data?.items.some((item) => item.id === focus);
  const target = focus && !targetInList && (type === "booking" || type === "reschedule" || type === "cancel")
    ? await readStaffAPI<{ patient_name: string; starts_at: string; status: string }>(locale,
      `/staff/appointment-notice-targets/${focus}?type=${type}`) : null;
  const visit = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", { timeZone: "Asia/Tehran", dateStyle: "long", timeStyle: "short" });
  const focusStatus: Record<string, string> = fa
    ? { pending_review: "در انتظار بررسی", confirmed: "تأییدشده", expired: "منقضی‌شده", approved: "تأییدشده",
      rejected: "ردشده", cancelled: "لغوشده", needs_alternative: "نیازمند زمان جایگزین" }
    : { pending_review: "Awaiting review", confirmed: "Confirmed", expired: "Expired", approved: "Approved",
      rejected: "Declined", cancelled: "Cancelled", needs_alternative: "Another time needed" };

  return <StaffScreen locale={locale} account={account} tab={tab}>
    {tab === "chat" && (account.capabilities.includes("conversation.read")
      ? <StaffChat locale={locale} csrf={account.csrf_token} canClose={account.capabilities.includes("conversation.close")} />
      : <div className="space-y-4">
        <StaffChatUnavailable locale={locale} />
        {account.capabilities.includes("conversation.assign") && <ConversationAssignment locale={locale} csrf={account.csrf_token} />}
      </div>)}
    {target && <section id={`request-${focus}`} className="grid gap-2 rounded-lg border border-border p-3 target:ring-2">
      <h2 className="font-semibold">{fa ? "درخواست مرتبط با اعلان" : "Request from notification"}</h2>
      {target.data ? <>
        <p><bdi>{target.data.patient_name}</bdi></p>
        <p>{focusStatus[target.data.status]}</p>
        <time dateTime={target.data.starts_at}>{visit.format(new Date(target.data.starts_at))}</time>
      </> : <p role="status">{fa ? "این درخواست در دسترس نیست." : "This request is unavailable."}</p>}
    </section>}
    {canManageAppointments && <a className="control focus-ring" href={`/${locale}/calendar`}>
      {fa ? "تقویم نوبت‌های مراجعه" : "Appointment calendar"}
    </a>}
    {canManageAppointments && <RequestHistoryFilters locale={locale} href={requestPath} dates={dates}
      search={{ value: queueSearch, label: fa ? "نام بیمار در صف رزرو" : "Patient in booking queue" }}
      status={{ name: "change_status", value: changeStatus, options: changeStatuses,
        label: fa ? "وضعیت درخواست تغییر یا لغو" : "Change or cancellation status" }} />}
    {tab === "requests" && (queue?.data ? <BookingQueue locale={locale} items={queue.data.items} csrf={canManageAppointments ? account.csrf_token : undefined} />
      : <p>{canManageAppointments
        ? (fa ? "بارگیری درخواست‌ها ممکن نشد." : "Requests could not be loaded.")
        : (fa ? "صف درخواست‌ها برای حساب شما در دسترس نیست." : "The request queue is unavailable for your account.")}</p>)}
    {queue?.data?.next_cursor && <a className="focus-ring justify-self-start underline" href={`${requestPath}?${new URLSearchParams({
      ...pageQuery, booking_cursor: queue.data.next_cursor,
    })}`}>{fa ? "رزروهای بعدی صف" : "Next bookings in queue"}</a>}
    {manualPatient?.data && doctors?.data && !manualPatient.data.blocked && <ManualAppointment locale={locale}
      csrf={account.csrf_token} patient={manualPatient.data} doctors={doctors.data} />}
    {canManageAppointments && (appointments?.data && changes?.data
      ? <StaffAppointmentWorkflow locale={locale} csrf={account.csrf_token} appointments={appointments.data.items} changes={changes.data.items} />
      : <p role="alert">{fa ? "بارگیری نوبت‌ها و تغییرات ممکن نشد." : "Appointments and changes could not be loaded."}</p>)}
    {changes?.data?.next_cursor && <a className="focus-ring justify-self-start underline" href={`${requestPath}?${new URLSearchParams({
      ...pageQuery, change_cursor: changes.data.next_cursor,
    })}`}>{fa ? "درخواست‌های تغییر و لغو قدیمی‌تر" : "Older change and cancellation requests"}</a>}
    {appointments?.data?.next_cursor && <a className="focus-ring justify-self-start underline" href={`${requestPath}?${new URLSearchParams({
      ...pageQuery, appointment_cursor: appointments.data.next_cursor,
    })}`}>{fa ? "نوبت‌های قدیمی‌تر" : "Older appointments"}</a>}
    {canManageAppointments && (noShows?.data ? <>
      <a className="focus-ring justify-self-start underline" href={`/${locale}/requests?${noShowAll ? "" : "no_show_all=1"}#no-show-followups`}>
        {noShowAll ? (fa ? "پیگیری‌های در انتظار" : "Pending follow-ups") : (fa ? "سابقه پیگیری عدم مراجعه" : "Missed appointment history")}
      </a>
      <NoShowFollowUps locale={locale} realm="staff" page={noShows.data} csrf={account.csrf_token}
        nextHref={noShows.data.next_before
          ? `/${locale}/requests?no_show_all=${noShowAll ? "1" : "0"}&no_show_before=${noShows.data.next_before}#no-show-followups`
          : undefined} />
    </> : <p role="alert">{fa ? "دریافت پیگیری عدم مراجعه ممکن نشد." : "Missed appointment follow-ups could not be loaded."}</p>)}
    {canManageAppointments && (reviews?.data
      ? <PaymentReviews locale={locale} page={reviews.data} csrf={account.csrf_token} />
      : <p role="alert">{fa ? "بارگیری پرداخت‌ها ممکن نشد." : "Payments could not be loaded."}</p>)}
    {tab === "settings" && <div className="grid gap-6">
      {canEditAccounts && (accounts?.data
        ? <StaffAccounts locale={locale} page={accounts.data} actor={account.id} csrf={account.csrf_token} query={staffQuery} filters={staffFilters} />
        : <p role="alert">{fa ? "بارگیری حساب کارکنان ممکن نشد." : "Staff accounts could not be loaded."}</p>)}
      {canEditSchedule && (schedule?.data
        ? <ClinicScheduleForm locale={locale} csrf={account.csrf_token} initial={schedule.data} />
        : <p role="alert">{fa ? "بارگیری برنامه کاری ممکن نشد." : "The clinic schedule could not be loaded."}</p>)}
      {canEditBanks && (banks?.data
        ? <BankDirectory locale={locale} csrf={account.csrf_token} initial={banks.data} />
        : <p role="alert">{fa ? "بارگیری فهرست بانک‌ها ممکن نشد." : "The bank directory could not be loaded."}</p>)}
      {canEditGateway && (gateway?.data
        ? <PaymentGatewaySettings locale={locale} csrf={account.csrf_token} initial={gateway.data} />
        : <p role="alert">{fa ? "بارگیری تنظیمات درگاه ممکن نشد." : "Gateway settings could not be loaded."}</p>)}
      {canEditCaptcha && (captcha?.data
        ? <ArCaptchaSettings locale={locale} csrf={account.csrf_token} initial={captcha.data}
          publicOrigin={process.env.BITA_PATIENT_ORIGIN ?? ""} />
        : <p role="alert">{fa ? "بارگیری تنظیمات کپچا ممکن نشد." : "ArCaptcha settings could not be loaded."}</p>)}
      <section className="grid gap-3">
        <h2 className="text-xl font-semibold">{fa ? "پروفایل من" : "My profile"}</h2>
        {profile?.data ? <StaffProfileForm locale={locale} account={account} initial={profile.data} />
          : <p role="alert">{fa ? "بارگیری پروفایل ممکن نشد." : "Your profile could not be loaded."}</p>}
      </section>
      <StaffLogout locale={locale} csrf={account.csrf_token} />
    </div>}
  </StaffScreen>;
}
