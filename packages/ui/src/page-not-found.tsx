import type { Locale } from "./locale";

const copy = {
  fa: {
    title: "۴۰۴ — صفحه پیدا نشد",
    message: "صفحهٔ درخواستی در دسترس نیست.",
  },
  en: {
    title: "404 — Page not found",
    message: "The requested page is unavailable.",
  },
};

export const pageNotFoundTitle = (locale: Locale) => copy[locale].title;

export function PageNotFound({ locale }: { locale: Locale }) {
  const text = copy[locale];
  return (
    <>
      <title>{text.title}</title>
      <main className="page-frame min-h-dvh place-content-center text-center">
        <h1 className="text-2xl font-semibold leading-tight">{text.title}</h1>
        <p>{text.message}</p>
      </main>
    </>
  );
}
