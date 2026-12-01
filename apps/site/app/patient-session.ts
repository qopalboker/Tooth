import type { Locale } from "@bita/ui";
import { readPanelAPI } from "@bita/ui/server-api";
import { cookies } from "next/headers";
import { redirect } from "next/navigation";

export type PatientAccount = {
  id: string;
  first_name: string;
  last_name: string;
  blocked: boolean;
  has_booklet: boolean;
  locale: Locale;
  notifications_enabled: boolean;
  version: number;
  csrf_token: string;
  capabilities: string[];
};

export async function requirePatient(locale: Locale): Promise<PatientAccount> {
  const session = (await cookies()).get("bita_patient_session");
  if (!session || !/^[a-f0-9]{64}$/.test(session.value)) redirect(`/${locale}/portal/login`);
  const result = await readPanelAPI<PatientAccount>(
    "/patient/me", process.env.BITA_PATIENT_ORIGIN ?? "", `bita_patient_session=${session.value}`,
  );
  if (result.status === 401) redirect(`/${locale}/portal/login`);
  if (!result.data) throw new Error("Patient session service unavailable");
  return result.data;
}
