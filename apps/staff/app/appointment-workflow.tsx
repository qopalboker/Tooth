"use client";

import { VisitSlotPicker, useChatLive, type Locale } from "@bita/ui";
import { useRouter } from "next/navigation";
import { useRef, useState } from "react";

type Option = { label: string; action?: string; reason?: string; chooseSlot?: boolean };

export function AppointmentForm({ locale, csrf, endpoint, availability, version, options, doctorID }: {
  locale: Locale; csrf: string; endpoint: string; availability?: string;
  version?: number; options: Option[]; doctorID?: string;
}) {
  const fa = locale === "fa";
  const router = useRouter();
  const [selected, setSelected] = useState<number>();
  const [slot, setSlot] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState(false);
  const replay = useRef<{ body: string; key: string } | null>(null);
  const option = selected === undefined ? undefined : options[selected];

  async function submit() {
    if (!option || loading || option.chooseSlot && !slot) return;
    const body = JSON.stringify({ version, action: option.action, reason: option.reason, doctor_id: doctorID,
      ...(option.chooseSlot ? { slot_id: slot } : {}) });
    if (replay.current?.body !== body) replay.current = { body, key: crypto.randomUUID() };
    setLoading(true);
    setError(false);
    try {
      const result = await fetch(endpoint, { method: "POST", body,
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": replay.current.key },
      });
      if (!result.ok) {
        if (result.status === 409) router.refresh();
        throw new Error("Appointment update failed");
      }
      setSelected(undefined);
      setSlot("");
      router.refresh();
    } catch {
      setError(true);
    } finally {
      setLoading(false);
    }
  }

  return <div className="grid gap-2">
    {option ? <form className="grid gap-2" onSubmit={(event) => { event.preventDefault(); void submit(); }}>
      <p className="font-medium">{option.label}</p>
      {option.chooseSlot && availability && <VisitSlotPicker locale={locale} endpoint={availability} selected={slot} onSelect={setSlot} />}
      <div className="flex flex-wrap gap-2">
        <button className="control focus-ring" disabled={loading || option.chooseSlot && !slot}>{fa ? "ثبت تصمیم" : "Confirm action"}</button>
        <button type="button" className="control focus-ring" disabled={loading} onClick={() => setSelected(undefined)}>
          {fa ? "بازگشت" : "Back"}
        </button>
      </div>
    </form> : <div className="flex flex-wrap gap-2">{options.map((entry, index) => <button
      className="control focus-ring" key={entry.label} onClick={() => { setSelected(index); setSlot(""); setError(false); }}>
      {entry.label}
    </button>)}</div>}
    {error && <p role="alert">{fa ? "ثبت ممکن نشد. وضعیت درخواست و زمان‌های آزاد را بررسی کنید." : "The action could not be saved. Check the request and available times."}</p>}
  </div>;
}

export type StaffAppointment = {
  id: string;
  starts_at: string;
  doctor?: string;
  patient_name: string;
  version: number;
  status: "confirmed" | "pending_review" | "cancelled" | "no_show";
  can_mark_no_show?: boolean;
};

export type StaffAppointmentChange = {
  id: string;
  appointment_id: string;
  status: "pending_review" | "approved" | "rejected" | "cancelled" | "needs_alternative";
  type: "reschedule" | "cancel";
  reason?: string;
  handled_by?: string;
  previous_start: string;
  requested_start?: string;
  patient_name: string;
  version: number;
};

function appointmentStaffOptions(locale: Locale, booking: boolean): Option[] {
  const fa = locale === "fa";
  return [
    { label: fa ? "تایم پر است؛ انتقال به زمان دیگر" : "Time unavailable — choose another", chooseSlot: true,
      reason: "time_full", action: booking ? "reject_booking" : "reschedule" },
    { label: fa ? "لغو به درخواست بیمار" : "Cancel at the patient's request",
      reason: "patient_cancelled", action: booking ? "reject_booking" : "cancel" },
    { label: fa ? "لغو به درخواست پزشک" : "Cancel at the doctor's request",
      reason: "doctor_cancelled", action: booking ? "reject_booking" : "cancel" },
  ];
}

export function BookingDecisionForm({ locale, csrf, id, doctorID, version }: {
  locale: Locale; csrf: string; id: string; doctorID: string; version: number;
}) {
  return <AppointmentForm locale={locale} csrf={csrf} version={version}
    endpoint={`/api/v1/staff/appointment-requests/${id}/decisions`}
    availability={`/api/v1/staff/appointment-availability?doctor_id=${doctorID}`}
    options={[{ action: "approve", label: locale === "fa" ? "تأیید رزرو" : "Approve booking" },
      ...appointmentStaffOptions(locale, true)]} />;
}

export function StaffAppointmentWorkflow({ appointments, changes, locale, csrf }: {
  appointments: StaffAppointment[]; changes: StaffAppointmentChange[]; locale: Locale; csrf: string;
}) {
  const router = useRouter();
  useChatLive({ realm: "staff", topic: "requests", onEvent: () => router.refresh(), onReady: () => router.refresh() });
  const fa = locale === "fa";
  const date = new Intl.DateTimeFormat(fa ? "fa-IR" : "en-GB", { timeZone: "Asia/Tehran", dateStyle: "long", timeStyle: "short" });
  const format = (value: string) => date.format(new Date(value));
  const statuses = fa
    ? { pending_review: "در انتظار بررسی", approved: "تأییدشده", rejected: "ردشده", cancelled: "لغوشده", needs_alternative: "نیازمند زمان جایگزین" }
    : { pending_review: "Awaiting review", approved: "Approved", rejected: "Declined", cancelled: "Cancelled", needs_alternative: "Another time needed" };
  const labels = fa ? { reschedule: "درخواست‌های تغییر ساعت", cancel: "درخواست‌های لغو نوبت" }
    : { reschedule: "Reschedule requests", cancel: "Cancellation requests" };
  return <div className="grid gap-4">
    {(["reschedule", "cancel"] as const).map((type) => {
      const group = changes.filter((change) => change.type === type);
      return <section className="grid gap-2" key={type}>
        <h2 className="text-xl font-semibold">{labels[type]}</h2>
        {!group.length ? <p>{fa ? "درخواستی ثبت نشده است." : "There are no requests."}</p>
          : <ul className="grid gap-2">{group.map((change) => <li id={`request-${change.id}`} className="grid gap-2 rounded-lg border border-border p-3 target:ring-2" key={change.id}>
            <p className="font-semibold"><bdi>{change.patient_name}</bdi></p>
            <p>{statuses[change.status]}</p>
            <p>{format(change.previous_start)}</p>
            {change.requested_start && <p>{fa ? "زمان پیشنهادی" : "Proposed time"} <time dateTime={change.requested_start}>{format(change.requested_start)}</time></p>}
            {change.handled_by && <p>{fa ? "رسیدگی توسط" : "Reviewed by"} <bdi>{change.handled_by}</bdi></p>}
            {change.status === "pending_review" && <AppointmentForm key={change.version} locale={locale} csrf={csrf}
              endpoint={`/api/v1/staff/appointment-changes/${change.id}/decisions`} version={change.version} options={[
                { action: "approve", label: fa ? "تأیید درخواست" : "Approve request" },
                { action: "reject", label: fa ? "رد درخواست" : "Decline request" },
              ]} />}
            {change.status === "needs_alternative" && <AppointmentForm key={change.version} locale={locale} csrf={csrf}
              endpoint={`/api/v1/staff/appointment-replacements/${change.id}/selection`}
              availability={`/api/v1/staff/appointments/${change.appointment_id}/slots`} version={change.version}
              options={[{ label: fa ? "نهایی کردن زمان جایگزین" : "Confirm another time", chooseSlot: true }]} />}
          </li>)}</ul>}
      </section>;
    })}
    {!!appointments.length && <section className="grid gap-2">
      <h2 className="text-xl font-semibold">{fa ? "نوبت‌های ثبت‌شده" : "Scheduled appointments"}</h2>
      <ul className="grid gap-2">{appointments.map((item) => <li className="grid gap-2 rounded-lg border border-border p-3" key={item.id}>
        <p className="font-semibold"><bdi>{item.patient_name}</bdi></p>
        <time dateTime={item.starts_at}>{format(item.starts_at)}</time>
        {item.doctor && <p><bdi>{item.doctor}</bdi></p>}
        {item.status === "no_show" ? <p>{fa ? "عدم مراجعه" : "No-show"}</p> : item.status === "cancelled"
          ? <p>{statuses.cancelled}</p> :
          <AppointmentForm key={item.version} locale={locale} csrf={csrf} endpoint={`/api/v1/staff/appointments/${item.id}/actions`}
          availability={`/api/v1/staff/appointments/${item.id}/slots`} version={item.version}
          options={[
            ...appointmentStaffOptions(locale, false),
            ...(item.can_mark_no_show
              ? [{ action: "no_show", label: fa ? "ثبت عدم مراجعه" : "Mark no-show" }] : []),
          ]} />}
      </li>)}</ul>
    </section>}
  </div>;
}

export type ManualDoctor = { id: string; display_name: string };

export function ManualAppointment({ patient, doctors, locale, csrf }: {
  patient: { id: string; first_name: string; last_name: string }; doctors: ManualDoctor[]; locale: Locale; csrf: string;
}) {
  const [doctor, setDoctor] = useState("");
  const fa = locale === "fa";
  return <section className="grid gap-2 rounded-lg border border-border p-3">
    <h2 className="font-semibold">{fa ? "ثبت دستی نوبت" : "Book an appointment for a patient"}</h2>
    <p><bdi>{patient.first_name} {patient.last_name}</bdi></p>
    <label className="grid gap-1">{fa ? "پزشک" : "Doctor"}
      <select className="control focus-ring w-full max-w-xs" value={doctor} onChange={(event) => setDoctor(event.target.value)}>
        <option value="">{fa ? "انتخاب پزشک" : "Choose a doctor"}</option>
        {doctors.map((item) => <option value={item.id} key={item.id}>{item.display_name}</option>)}
      </select>
    </label>
    {doctor && <AppointmentForm key={doctor} locale={locale} csrf={csrf} doctorID={doctor}
      endpoint={`/api/v1/staff/patients/${patient.id}/manual-appointments`}
      availability={`/api/v1/staff/calendar/availability?doctor_id=${doctor}`}
      options={[{ label: fa ? "انتخاب زمان نوبت" : "Choose an appointment time", chooseSlot: true }]} />}
  </section>;
}
