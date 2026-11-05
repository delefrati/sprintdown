<script setup lang="ts">
import { computed, ref } from "vue";
import { RouterLink, useRoute, useRouter } from "vue-router";
import TicketCard from "../components/TicketCard.vue";
import { dragging, moveTicket, notices } from "../moves";
import { loadedBoard as b, sortedTickets } from "../store";
import type { Field, Ticket } from "../types";
import { boardPath, isDone, points, reportPath, sprintLabel, ticketCount } from "../tickets";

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

// options are the sprints to work in: the active and planned ones, and
// Backlog. A closed sprint is only there while it's the one shown, as when
// opened from a link.
const options = computed(() => {
  const opts: [string, string][] = b.value.sprints
    .filter((s) => s.state !== "closed" || String(s.number) === sprint.value)
    .map((s) => [
      String(s.number),
      sprintLabel(String(s.number)) + (s.number === b.value.current_sprint ? " (current)"
        : s.state === "closed" ? " (closed)" : s.state === "active" ? " (active)" : ""),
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

// Target is somewhere a card can be dropped: a status column, or another
// sprint.
interface Target {
  key: string;
  field: Field;
  to: string;
}

// One column per status, plus one for statuses that aren't configured, which
// isn't a drop target. Keys are prefixed, so a status named "other" can't
// clash with that column.
const columns = computed(() => {
  const known = new Set(b.value.statuses);
  const col = (key: string, title: string, target: Target | null, ts: Ticket[]) =>
    ({ key, title, target, tickets: ts, points: points(ts) });
  const cols = b.value.statuses.map((s) => {
    const key = "status:" + s;
    return col(key, s, { key, field: "status", to: s }, tickets.value.filter((t) => t.status === s));
  });
  const other = tickets.value.filter((t) => !known.has(t.status));
  if (other.length) cols.push(col("other", "Unknown status", null, other));
  return cols;
});

// sprintTargets are the sprints in the select other than this one, which a
// card can be dropped on even when they have no tickets. Closed sprints
// aren't in the select, except the one shown, which isn't a target.
const sprintTargets = computed(() =>
  options.value
    .filter(([v]) => v !== sprint.value)
    .map(([v]): Target & { label: string } => ({ key: "sprint:" + v, field: "sprint", to: v, label: sprintLabel(v) })));

// over is the drop target under a drag, to highlight it.
const over = ref("");

function dragOver(e: DragEvent, target: Target | null) {
  const t = dragging.value;
  if (!t || !target || t[target.field] === target.to) return; // not a drop target for this card
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
  over.value = target.key;
}

function dragLeave(e: DragEvent, target: Target | null) {
  const into = e.relatedTarget as Node | null;
  if (target && over.value === target.key && !(into && (e.currentTarget as Node).contains(into))) over.value = "";
}

// drop clears the drag here as well as on dragend: a status move redraws the
// card in another column, so its dragend may not fire.
function drop(e: DragEvent, target: Target | null) {
  const t = dragging.value;
  if (!t || !target) return;
  e.preventDefault();
  dragging.value = null;
  over.value = "";
  moveTicket(t, target.field, target.to);
}
</script>

<template>
  <div class="toolbar">
    <select v-model="sprint" aria-label="Sprint">
      <option v-for="[v, label] in options" :key="v" :value="v">{{ label }}</option>
    </select>
    <div class="sprint-info">
      <span v-if="sp">{{ sp.start }} → {{ sp.end }}</span>
      <span v-if="sp?.goal" class="goal">{{ sp.goal }}</span>
      <span class="muted">{{ ticketCount(tickets.length) }} · {{ points(done) }} of {{ points(tickets) }} points done</span>
      <RouterLink v-if="sp && sp.state !== 'planned'" class="report-link" :to="reportPath(sprint)">Sprint report</RouterLink>
    </div>
  </div>
  <div v-if="sprintTargets.length" class="sprint-targets" :class="{ dragging }">
    <span class="muted">Drop a card here to move it to</span>
    <div v-for="s in sprintTargets" :key="s.key" class="sprint-target" :class="{ over: over === s.key }"
      @dragover="dragOver($event, s)" @dragleave="dragLeave($event, s)" @drop="drop($event, s)">
      {{ s.label }}
    </div>
  </div>
  <ul v-if="notices.size" class="notices">
    <li v-for="[id, n] in notices" :key="id" class="banner" :class="n.kind">
      <span>{{ n.text }}</span>
      <button type="button" :aria-label="'Dismiss the message about ' + id" @click="notices.delete(id)">×</button>
    </li>
  </ul>
  <div class="columns">
    <section v-for="c in columns" :key="c.key" class="column" :class="{ other: !c.target, over: over === c.key }"
      @dragover="dragOver($event, c.target)" @dragleave="dragLeave($event, c.target)" @drop="drop($event, c.target)">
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
