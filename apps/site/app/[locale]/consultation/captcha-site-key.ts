import { readPanelAPI } from "@bita/ui/server-api";

export async function readArCaptchaSiteKey() {
  if (!process.env.BITA_INTERNAL_API) return process.env.BITA_ARCAPTCHA_SITE_KEY;
  try {
    const response = await readPanelAPI<{ site_key: string }>(
      "/public/consultation-captcha", process.env.BITA_PATIENT_ORIGIN ?? "", "",
    );
    return response.data?.site_key || undefined;
  } catch {
    return undefined;
  }
}
