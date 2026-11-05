<script setup lang="ts">
import { computed } from "vue";
import { useRoute, useRouter } from "vue-router";
import TicketCard from "../components/TicketCard.vue";
import { loadedBoard as b, sortedTickets } from "../store";
import { boardPath, isDone, points, sprintLabel } from "../tickets";

const route = useRoute();
const router = useRouter();

// sprint is the one in the URL, or else the current one. Choosing another
// opens its board.
const sprint = computed({
  get: () => {
    const arg = route.params.sprint;
    if (typeof arg === "string" && arg) return arg;
    return b.value.current_sprint != null ? String(b.value.current_sprint) : "backlog";
  },
  set: (v: string) => router.push(boardPath(v)),
});

const options = computed(() => {
  const opts: [string, string][] = b.value.sprints.map((s) => [
    String(s.number),
    sprintLabel(String(s.number)) + (s.number === b.value.current_sprint ? " (current)" : ""),
  ]);
  opts.push(["backlog", "Backlog"]);
  if (!opts.some(([v]) => v === sprint.value)) {
    opts.unshift([sprint.value, sprintLabel(sprint.value) + " (not in the sprints file)"]);
  }
  return opts;
});

const tickets = computed(() => sortedTickets.value.filter((t) => t.sprint === sprint.value));
const sp = computed(() => b.value.sprints.find((s) => String(s.number) === sprint.value));
const done = computed(() => tickets.value.filter((t) => isDone(b.value, t.status)));

// One column per status, plus one for statuses that aren't configured. Keys
// are prefixed, so a status named "other" can't clash with that column.
const columns = computed(() => {
  const known = new Set(b.value.statuses);
  const col = (key: string, title: string, ts: typeof tickets.value) => ({ key, title, tickets: ts, points: points(ts) });
  const cols = b.value.statuses.map((s) => col("status:" + s, s, tickets.value.filter((t) => t.status === s)));
  const other = tickets.value.filter((t) => !known.has(t.status));
  if (other.length) cols.push(col("other", "Unknown status", other));
  return cols;
});
</script>

<template>
  <div class="toolbar">
    <select v-model="sprint" aria-label="Sprint">
      <option v-for="[v, label] in options" :key="v" :value="v">{{ label }}</option>
    </select>
    <div class="sprint-info">
      <span v-if="sp">{{ sp.start }} → {{ sp.end }}</span>
      <span v-if="sp?.goal" class="goal">{{ sp.goal }}</span>
      <span class="muted">{{ tickets.length }} tickets · {{ points(done) }} of {{ points(tickets) }} points done</span>
    </div>
  </div>
  <div class="columns">
    <section v-for="c in columns" :key="c.key" class="column" :class="{ other: c.key === 'other' }">
      <h2>
        {{ c.title }}<span class="count">{{ c.tickets.length + (c.points ? " · " + c.points + " pts" : "") }}</span>
      </h2>
      <template v-if="c.tickets.length">
        <TicketCard v-for="t in c.tickets" :key="t.path" :ticket="t" />
      </template>
      <p v-else class="empty">No tickets</p>
    </section>
  </div>
</template>
