export const locales = ["fa", "en"] as const;
export type Locale = (typeof locales)[number];

export const localeCookie = "bita_locale";

export function isLocale(value: string | undefined): value is Locale {
  return value === "fa" || value === "en";
}

export function localeFromCookies(cookies: string | null): Locale {
  const match = cookies?.split(";").map((part) => part.trim())
    .find((part) => part.startsWith(`${localeCookie}=`));
  const value = match?.slice(localeCookie.length + 1);
  return isLocale(value) ? value : "fa";
}

export function localeRedirect(request: Request) {
  const locale = localeFromCookies(request.headers.get("cookie"));
  return new Response(null, {
    status: 307,
    headers: { Location: `/${locale}`, "Cache-Control": "private, no-store" },
  });
}
