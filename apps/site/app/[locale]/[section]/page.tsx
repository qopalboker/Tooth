import { isLocale, LanguagePicker, PageHeading } from "@bita/ui";
import { notFound } from "next/navigation";
import { isSection, sectionCopy, sections } from "../../public-content";
import { publicMetadata } from "../../public-seo";

export const dynamicParams = false;
export const dynamic = "force-dynamic";
export function generateStaticParams() {
  return sections.map((section) => ({ section }));
}

const controls = {
  fa: { home: "بازگشت به خانه", consultation: "شروع مشاوره اولیه رایگان" },
  en: { home: "Back to home", consultation: "Start a free initial consultation" },
};

type SectionProps = { params: Promise<{ locale: string; section: string }> };

export async function generateMetadata({ params }: SectionProps) {
  const { locale, section } = await params;
  if (!isLocale(locale) || !isSection(section)) notFound();
  const content = sectionCopy(section, locale);
  return publicMetadata(locale, section, content.title, content.description);
}

export default async function PublicSectionPage({ params }: SectionProps) {
  const { locale, section } = await params;
  if (!isLocale(locale) || !isSection(section)) notFound();

  const content = sectionCopy(section, locale);
  const text = controls[locale];
  return (
    <div className="page-frame">
      <header className="top-bar">
        <a className="focus-ring control" href={`/${locale}`}>{text.home}</a>
        <LanguagePicker locale={locale} path={`/${section}`} />
      </header>
      <main className="surface space-y-4">
        <PageHeading>{content.title}</PageHeading>
        <p>{content.description}</p>
        {content.entries?.map((entry) => (
          <section className="space-y-1" key={entry.title}>
            <h2 className="text-xl font-semibold">{entry.title}</h2>
            <p>{entry.text}</p>
          </section>
        ))}
        <a className="focus-ring control" href={`/${locale}/consultation`}>{text.consultation}</a>
      </main>
    </div>
  );
}
