"use client";

import { localeCookie, type Locale } from "./locale";

export function LanguagePicker({ locale, path }: { locale: Locale; path: string }) {
  const other = locale === "fa" ? "en" : "fa";
  const label = other === "fa" ? "فارسی" : "English";

  function rememberLocale() {
    const secure = window.location.protocol === "https:" ? "; Secure" : "";
    document.cookie = `${localeCookie}=${other}; Path=/; Max-Age=31536000; SameSite=Lax${secure}`;
  }

  return (
    <a className="focus-ring control" href={`/${other}${path}`} lang={other} hrefLang={other}
      dir={other === "fa" ? "rtl" : "ltr"} onClick={rememberLocale}>
      {label}
    </a>
  );
}
