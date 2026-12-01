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
};

export async function requireStaff(locale: Locale): Promise<StaffAccount> {
  const session = (await cookies()).get("bita_staff_session");
  if (!session || !/^[a-f0-9]{64}$/.test(session.value)) redirect(`/${locale}/login`);

  const origin = process.env.BITA_STAFF_ORIGIN ?? "";
  const result = await readPanelAPI<StaffAccount>("/staff/me", origin, `bita_staff_session=${session.value}`);
  if (result.status === 401) redirect(`/${locale}/login`);
  if (!result.data) throw new Error("Staff session service unavailable");
  return result.data;
}
