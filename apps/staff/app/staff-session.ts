import type { Locale } from "@bita/ui";
import { readPanelAPI } from "@bita/ui/server-api";
import { cookies } from "next/headers";
import { redirect } from "next/navigation";

export type StaffAccount = {
  id: string;
  username: string;
  role: "doctor" | "assistant" | "secretary" | "superadmin";
  enabled: boolean;
  csrf_token: string;
  capabilities: string[];
  profile_complete: boolean;
  profile_required: boolean;
  password_change_required: boolean;
};

export async function requireStaff(locale: Locale, allowSetup = false): Promise<StaffAccount> {
  const result = await readStaffAPI<StaffAccount>(locale, "/staff/me");
  if (!result.data) throw new Error("Staff session service unavailable");
  if (!allowSetup && (result.data.password_change_required || result.data.profile_required)) redirect(`/${locale}/setup`);
  return result.data;
}

export type StaffPatient = {
  id: string;
  first_name: string;
  last_name: string;
  mobile: string;
  blocked: boolean;
};

export type StaffPatientPage = { items: StaffPatient[]; next_cursor?: string };

export async function readStaffAPI<T>(locale: Locale, path: string) {
  const session = (await cookies()).get("bita_staff_session");
  if (!session || !/^[a-f0-9]{64}$/.test(session.value)) redirect(`/${locale}/login`);
  const result = await readPanelAPI<T>(path, process.env.BITA_STAFF_ORIGIN ?? "", `bita_staff_session=${session.value}`);
  if (result.status === 401) redirect(`/${locale}/login`);
  return result;
}
