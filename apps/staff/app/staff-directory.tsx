"use client";

import { useState, type FormEvent } from "react";
import type { Locale } from "@bita/ui";
import type { StaffPatientPage } from "./staff-session";

export function StaffDirectory({ locale, initial }: { locale: Locale; initial: StaffPatientPage }) {
  const [results, setResults] = useState(initial);
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const fa = locale === "fa";

  async function search(term: string, cursor?: string) {
    if (busy) return;
    const params = new URLSearchParams({ q: term, limit: "20" });
    if (cursor) params.set("cursor", cursor);
    setBusy(true);
    setError("");
    try {
      const response = await fetch(`/api/v1/staff/patients?${params}`, { cache: "no-store" });
      if (response.status === 401) {
        window.location.assign(`/${locale}/login`);
        return;
      }
      if (!response.ok) {
        setError(fa ? "جست‌وجو در دسترس نیست." : "Search is unavailable.");
        return;
      }
      const page = await response.json() as StaffPatientPage;
      setResults((previous) => ({
        items: cursor ? [...previous.items, ...page.items] : page.items,
        next_cursor: page.next_cursor,
      }));
      setQuery(term);
    } catch {
      setError(fa ? "ارتباط برقرار نشد." : "Connection failed.");
    } finally {
      setBusy(false);
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void search(String(new FormData(event.currentTarget).get("q") ?? "").trim());
  }

  return <section className="grid gap-3" aria-labelledby="patients-heading" aria-busy={busy}>
    <h2 className="text-xl font-semibold" id="patients-heading">{fa ? "بیماران" : "Patients"}</h2>
    <form method="post" className="flex flex-wrap items-end gap-2" onSubmit={submit}>
      <label className="grid grow gap-1">{fa ? "نام یا شماره موبایل" : "Name or mobile number"}
        <input className="control focus-ring w-full text-start" name="q" type="search" dir="auto" maxLength={80} />
      </label>
      <button className="control focus-ring font-semibold" type="submit" disabled={busy}>{fa ? "جست‌وجو" : "Search"}</button>
    </form>
    {error && <p role="alert">{error}</p>}
    {results.items.length === 0 && <p role="status">{fa ? "بیماری یافت نشد." : "No patients found."}</p>}
    <ul className="divide-y divide-border">
      {results.items.map((patient) => <li className="py-2" key={patient.id}>
        <a className="focus-ring flex min-h-11 flex-wrap items-center justify-between gap-2 rounded-lg px-2 hover:bg-sage"
          href={`/${locale}/patients/${patient.id}`}>
          <span className="font-semibold">{patient.first_name} {patient.last_name}</span>
          <bdi dir="ltr">{patient.mobile}</bdi>
        </a>
      </li>)}
    </ul>
    {results.next_cursor && <button className="control focus-ring justify-self-start" type="button" disabled={busy}
      onClick={() => void search(query, results.next_cursor)}>
      {fa ? "بیماران بیشتر" : "More patients"}
    </button>}
  </section>;
}
