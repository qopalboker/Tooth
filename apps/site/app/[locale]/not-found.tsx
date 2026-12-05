import { pageNotFoundTitle } from "@bita/ui";
import { NotFoundContent } from "./not-found-content";

export async function generateMetadata({ params }: { params: Promise<{ locale: string }> }) {
  const { locale } = await params;
  return { title: pageNotFoundTitle(locale === "fa" ? "fa" : "en") };
}
export default NotFoundContent;
