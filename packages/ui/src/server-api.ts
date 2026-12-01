import { request as requestHTTP, type IncomingMessage } from "node:http";
import { request as requestHTTPS } from "node:https";

async function readJSON<T>(response: IncomingMessage): Promise<T> {
  const chunks: Buffer[] = [];
  let size = 0;
  for await (const chunk of response) {
    const bytes = Buffer.isBuffer(chunk) ? chunk : Buffer.from(String(chunk));
    size += bytes.length;
    if (size > 1024 * 1024) throw new Error("Internal API response exceeded the size limit");
    chunks.push(bytes);
  }
  return JSON.parse(Buffer.concat(chunks).toString("utf8")) as T;
}

export async function readPanelAPI<T>(path: string, origin: string, cookie: string) {
  const endpoint = process.env.BITA_INTERNAL_API;
  if (!endpoint || !origin) throw new Error("Missing panel API configuration");
  const url = new URL(`/api/v1${path}`, endpoint);
  const request = url.protocol === "https:" ? requestHTTPS : requestHTTP;
  const response = await new Promise<IncomingMessage>((resolve, reject) => {
    const pending = request(url, {
      method: "GET",
      headers: { Host: new URL(origin).host, Cookie: cookie },
      signal: AbortSignal.timeout(5_000),
    }, resolve);
    pending.on("error", reject);
    pending.end();
  });
  const status = response.statusCode ?? 503;
  if (status !== 200) {
    response.resume();
    return { status, data: null };
  }
  return { status, data: await readJSON<T>(response) };
}
