import type { Locale } from "@bita/ui";

type SectionCopy = {
  title: string;
  description: string;
  entries?: readonly { title: string; text: string }[];
};

type PublicSection = {
  fa: SectionCopy;
  en: SectionCopy;
};

export const publicSections = {
  services: {
    fa: {
      title: "خدمات",
      description: "مشاوره اولیه درباره مشکلات دندان و درمان ریشه",
    },
    en: {
      title: "Services",
      description: "Initial consultation about tooth and root canal concerns.",
    },
  },
  doctor: {
    fa: {
      title: "معرفی پزشک",
      description: "دکتر بیتا میرسلطانی، متخصص اندودنتیکس",
    },
    en: {
      title: "About the doctor",
      description: "Dr. Bita Mirsoltani, endodontist.",
    },
  },
  faq: {
    fa: {
      title: "پرسش‌های متداول",
      description: "پاسخ به پرسش‌های مربوط به مشاوره آنلاین و مراجعه حضوری",
      entries: [
        {
          title: "مشاوره آنلاین برای چیست؟",
          text: "مشاوره اولیه برای بررسی مشکل دندان و گفتگو با تیم درمان است. تشخیص قطعی ممکن است به معاینه حضوری نیاز داشته باشد.",
        },
        {
          title: "آیا مشاوره آنلاین نوبت حضوری ایجاد می‌کند؟",
          text: "مشاوره در بخش چت پیگیری می‌شود. در صورت ثبت نیاز به مراجعه توسط تیم درمان، مسیر نوبت در پنل بیمار در دسترس قرار می‌گیرد.",
        },
      ],
    },
    en: {
      title: "Frequently asked questions",
      description: "Answers about online consultations and in-person visits.",
      entries: [
        {
          title: "What is an online consultation for?",
          text: "It is an initial review of a dental concern and a way to speak with the care team. A definitive diagnosis may require an in-person examination.",
        },
        {
          title: "Does an online consultation create an appointment?",
          text: "Consultations continue in chat. If an in-person visit is requested by the care team, booking options become available in the patient portal.",
        },
      ],
    },
  },
  articles: {
    fa: {
      title: "مقالات",
      description: "هنوز مقاله‌ای منتشر نشده است.",
    },
    en: {
      title: "Articles",
      description: "No articles have been published yet.",
    },
  },
  contact: {
    fa: {
      title: "تماس با مطب",
      description: "اطلاعات تماس مطب پس از تأیید در این صفحه قرار می‌گیرد.",
    },
    en: {
      title: "Contact",
      description: "Clinic contact details will appear here after review.",
    },
  },
  privacy: {
    fa: {
      title: "حریم خصوصی",
      description: "متن حریم خصوصی در حال بازبینی است.",
    },
    en: {
      title: "Privacy",
      description: "The privacy notice is under review.",
    },
  },
  terms: {
    fa: {
      title: "شرایط استفاده",
      description: "متن شرایط استفاده در حال بازبینی است.",
    },
    en: {
      title: "Terms of use",
      description: "The terms of use are under review.",
    },
  },
} satisfies Record<string, PublicSection>;

export type Section = keyof typeof publicSections;

export const sections = Object.keys(publicSections) as Section[];

export function isSection(value: string): value is Section {
  return Object.hasOwn(publicSections, value);
}

export function sectionCopy(section: Section, locale: Locale): SectionCopy {
  return publicSections[section][locale];
}
