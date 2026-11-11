// What the test-echo page shows: the last ticket echoed by the module's route.
import { shallowRef } from "vue";
import type { Context } from "../../moduleHost";

export interface Echo {
  board: string;
  id: string;
  title: string;
}

// echoed is the last echo.
export const echoed = shallowRef<Echo | null>(null);

// echo asks the module's route for the ticket's title, and opens the page
// that shows it.
export async function echo(ctx: Context, id: string): Promise<void> {
  const res = await ctx.api("ticket/" + encodeURIComponent(id));
  const body = await res.json();
  if (!res.ok) throw new Error(body.error || res.statusText);
  echoed.value = body;
  await ctx.open("");
}
