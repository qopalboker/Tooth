"use client";

import type { Locale } from "@bita/ui";
import { useEffect, useRef, useState, type FormEvent } from "react";

type VisitOptions = { marked: boolean; doctors: { id: string; username: string }[] };

export function VisitEligibility({ locale, id, version, csrf, actorID, onChange }: {
  locale: Locale; id: string; version: number; csrf: string; actorID: string; onChange: () => void;
}) {
  const fa = locale === "fa";
  const path = `/api/v1/staff/conversations/${id}/visit-eligibility`;
  const [options, setOptions] = useState<VisitOptions>();
  const [doctor, setDoctor] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const retry = useRef<{ body: string; key: string } | null>(null);
  const errorText = fa ? "ثبت نیاز به مراجعه تأیید نشد." : "The visit requirement could not be saved.";

  useEffect(() => {
    const controller = new AbortController();
    fetch(path, { signal: controller.signal, cache: "no-store" }).then(async (response) => {
      if (!response.ok) throw new Error("Visit options unavailable");
      const data: VisitOptions = await response.json();
      setOptions(data);
      setDoctor((selected) => selected || data.doctors.find(({ id }) => id === actorID)?.id ||
        (data.doctors.length === 1 ? data.doctors[0].id : ""));
    }).catch(() => {
      if (!controller.signal.aborted) setError(fa ? "دریافت اطلاعات مراجعه ممکن نشد." : "Visit options could not be loaded.");
    });
    return () => controller.abort();
  }, [path, actorID, fa, version]);

  async function mark(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!doctor || busy) return;
    const body = JSON.stringify({ doctor_id: doctor, version });
    if (retry.current?.body !== body) retry.current = { body, key: crypto.randomUUID() };
    setBusy(true);
    setError("");
    try {
      const response = await fetch(path, {
        method: "PUT", body,
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "Idempotency-Key": retry.current.key },
      });
      if (response.status === 409) onChange();
      if (!response.ok) throw new Error("Visit eligibility was not saved");
      setOptions({ marked: true, doctors: [] });
      onChange();
    } catch {
      setError(errorText);
    } finally {
      setBusy(false);
    }
  }

  return <section className="space-y-2 border-t border-border pt-3">
    {options?.marked ? <p role="status">{fa ? "نیاز به مراجعه حضوری ثبت شد." : "An in-person visit is required."}</p> :
      options && (options.doctors.length === 0
        ? <p>{fa ? "پزشک فعالی برای مراجعه در دسترس نیست." : "No active doctor is available for a visit."}</p>
        : <form className="flex flex-wrap items-end gap-2" onSubmit={(event) => void mark(event)}>
          <label className="grid gap-1">
            {fa ? "پزشک مراجعه" : "Visiting doctor"}
            <select className="control focus-ring" value={doctor} required disabled={busy}
              onChange={(event) => setDoctor(event.target.value)}>
              <option value="">{fa ? "انتخاب پزشک" : "Select a doctor"}</option>
              {options.doctors.map((item) => <option key={item.id} value={item.id}>{item.username}</option>)}
            </select>
          </label>
          <button className="control focus-ring" type="submit" disabled={busy}>
            {fa ? "نیاز به مراجعه حضوری" : "Require an in-person visit"}
          </button>
        </form>)}
    {error && <p role="alert">{error}</p>}
  </section>;
}
