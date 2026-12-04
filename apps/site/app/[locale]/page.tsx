import { isLocale, LanguagePicker } from "@bita/ui";
import { notFound } from "next/navigation";
import { sectionCopy, type Section } from "../public-content";
import { approvedPaths, publicMetadata, publicUrl } from "../public-seo";

const footerSections = ["faq", "contact", "privacy", "terms"] satisfies Section[];

const copy = {
  fa: {
    brand: "بیتا اندودنتیکس",
    navigation: "ناوبری سایت",
    footerNavigation: "پیوندهای پایین صفحه",
    serviceName: "مشاوره تخصصی اندودنتیکس",
    consultation: "شروع مشاوره اولیه رایگان",
    portal: "پنل بیمار",
    services: "خدمات",
    servicesDescription: "مشاوره اولیه درباره مشکلات دندان و درمان ریشه",
    doctor: "معرفی پزشک",
    doctorName: "دکتر بیتا میرسلطانی",
    specialty: "متخصص اندودنتیکس",
  },
  en: {
    brand: "BITA Endodontics",
    navigation: "Site navigation",
    footerNavigation: "Footer links",
    serviceName: "Specialist endodontic consultation",
    consultation: "Start a free initial consultation",
    portal: "Patient portal",
    services: "Services",
    servicesDescription: "Initial consultation about tooth and root canal concerns",
    doctor: "About the doctor",
    doctorName: "Dr. Bita Mirsoltani",
    specialty: "Endodontist",
  },
};

type PageProps = { params: Promise<{ locale: string }> };

export const dynamic = "force-dynamic";

export async function generateMetadata({ params }: PageProps) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  const text = copy[locale];
  return publicMetadata(locale, "", text.brand, text.serviceName);
}

export default async function Site({ params }: PageProps) {
  const { locale } = await params;
  if (!isLocale(locale)) notFound();
  const text = copy[locale];
  const home = `/${locale}`;
  const consultation = `${home}/consultation`;
  const structuredData = {
    "@context": "https://schema.org",
    "@type": "WebSite",
    name: text.brand,
    url: publicUrl(locale, ""),
    inLanguage: locale,
  };

  return (
    <>
      {approvedPaths.has("") && (
        <script type="application/ld+json"
          dangerouslySetInnerHTML={{ __html: JSON.stringify(structuredData).replace(/</g, "\\u003c") }} />
      )}
      <header className="public-header">
        <div className="public-width public-nav">
          <a className="focus-ring public-brand" href={home} aria-current="page">{text.brand}</a>
          <nav className="public-section-links" aria-label={text.navigation}>
            <a className="focus-ring" href={`${home}/services`}>{text.services}</a>
            <a className="focus-ring" href={`${home}/doctor`}>{text.doctor}</a>
          </nav>
          <div className="public-account">
            <a className="focus-ring control" href={`${home}/portal`}>{text.portal}</a>
            <LanguagePicker locale={locale} path="" />
          </div>
        </div>
      </header>
      <main>
        <section className="public-hero" aria-labelledby="public-title">
          <div className="public-width public-hero-content">
            <h1 id="public-title">{text.brand}</h1>
            <p>{text.serviceName}</p>
            <div className="public-hero-actions">
              <a className="public-cta" href={consultation}>{text.consultation}</a>
              <a className="public-secondary" href="#services">{text.services}</a>
            </div>
          </div>
        </section>
        <div className="public-width public-overview">
          <section id="services" aria-labelledby="public-services">
            <h2 id="public-services">{text.services}</h2>
            <p>{text.servicesDescription}</p>
          </section>
          <section id="doctor" aria-labelledby="public-doctor">
            <h2 id="public-doctor">{text.doctor}</h2>
            <p>{text.doctorName}</p>
            <p>{text.specialty}</p>
          </section>
        </div>
      </main>
      <footer className="public-footer">
        <div className="public-width public-footer-content">
          <a className="public-cta" href={consultation}>{text.consultation}</a>
          <nav className="public-footer-links" aria-label={text.footerNavigation}>
            {footerSections.map((section) => (
              <a key={section} href={`${home}/${section}`}>{sectionCopy(section, locale).title}</a>
            ))}
          </nav>
        </div>
      </footer>
    </>
  );
}
