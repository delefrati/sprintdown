// Downloads a PDF the pdf module's routes make.
import type { Context } from "../../moduleHost";

// download asks the module's route at path for a PDF, and saves it under the
// name the route gives it, or else fallback. It fails with the route's error,
// such as a ticket the board doesn't have.
export async function download(ctx: Pick<Context, "api">, path: string, fallback: string): Promise<void> {
  const res = await ctx.api(path);
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error || res.statusText);
  }
  const url = URL.createObjectURL(await res.blob());
  const a = document.createElement("a");
  a.href = url;
  a.download = savedName(res.headers.get("Content-Disposition")) || fallback;
  document.body.append(a);
  a.click();
  a.remove();
  // The browser has the file once the download starts.
  setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

// savedName is the file name a Content-Disposition header gives, "" for none.
export function savedName(header: string | null): string {
  return header?.match(/\bfilename="?([^";]+)"?/)?.[1] ?? "";
}
