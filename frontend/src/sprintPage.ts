// useSprintHistory is what the pages about one sprint's history share, such
// as the charts and the sprint report: the history, the time now, the sprint
// the URL picks with its range, and why there's nothing to show yet, if so.
import { computed } from "vue";
import { useRoute, useRouter } from "vue-router";
import { sprintRange, type Range } from "./history";
import { loadedBoard as b, useHistory } from "./store";
import { sprintLabel } from "./tickets";
import type { History } from "./types";

// Blocker says why a page has nothing to show; muted for a wait.
export interface Blocker {
  text: string;
  muted?: boolean;
}

// historyBlocker says why a page built on the history has nothing to show
// while the history isn't loaded: it's loading, or it failed. A failed
// refresh keeps the history already loaded.
export function historyBlocker(history: History | null, error: string): Blocker | null {
  if (history) return null;
  return error ? { text: "Couldn't load the history. " + error } : { text: "Loading the history…", muted: true };
}

// pathOf is the page's route for a sprint, such as chartsPath.
export function useSprintHistory(pathOf: (sprint: string) => string) {
  const route = useRoute();
  const router = useRouter();
  const { history, error, now } = useHistory();

  // started is the sprints that have started, which have a range.
  const started = computed(() => b.value.sprints.filter((s) => sprintRange(s, now.value)));

  // sprint is the one in the URL, or else the current one, or else the last
  // one that started. Choosing another opens its page.
  const sprint = computed({
    get: () => {
      const arg = route.params.sprint;
      if (typeof arg === "string" && arg) return arg;
      if (b.value.current_sprint != null) return String(b.value.current_sprint);
      const last = started.value[started.value.length - 1];
      return last ? String(last.number) : "";
    },
    set: (v: string) => router.push(pathOf(v)),
  });
  const sp = computed(() => b.value.sprints.find((s) => String(s.number) === sprint.value));
  // range keeps the same object while it doesn't move, as for a closed sprint
  // when now ticks, so what's built on it isn't worked out again.
  const range = computed((old: Range | null | undefined) => {
    const r = sp.value ? sprintRange(sp.value, now.value) : null;
    return old && r && old.from === r.from && old.to === r.to ? old : r;
  });

  // options are the sprints to pick from: the ones that started, and the one
  // in the URL.
  const options = computed(() => {
    const opts = started.value.map((s): [string, string] => [String(s.number),
      sprintLabel(String(s.number)) + (s.number === b.value.current_sprint ? " (current)" : "")]);
    if (sprint.value && !opts.some(([v]) => v === sprint.value)) opts.unshift([sprint.value, sprintLabel(sprint.value)]);
    return opts;
  });

  const blocker = computed((): Blocker | null => {
    const waiting = historyBlocker(history.value, error.value);
    if (waiting) return waiting;
    if (!sprint.value) return { text: "No sprint has started yet." };
    const s = sp.value, label = sprintLabel(sprint.value);
    if (!s) return { text: `There's no ${label} in the sprints file.` };
    if (range.value) return null;
    return {
      text: s.state === "closed" ? `${label} has no history to show: its dates, ${s.start} → ${s.end}, aren't a range.`
        : `${label} starts on ${s.start}.`,
    };
  });

  return { history, now, sprint, sp, range, options, blocker };
}
