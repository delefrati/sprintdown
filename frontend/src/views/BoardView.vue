<script setup lang="ts">
import { computed, ref } from "vue";
import { RouterLink, useRoute, useRouter } from "vue-router";
import SyncReasons from "../components/SyncReasons.vue";
import Avatar from "../components/Avatar.vue";
import TicketCard from "../components/TicketCard.vue";
import MoveNotices from "../components/MoveNotices.vue";
import SelectionMenu from "../components/SelectionMenu.vue";
import { dragged, dragging, dropClass, middles, placeTicket, placeTickets, slotForAll } from "../moves";
import { sendTo, useSelection } from "../selection";
import { inOrder, loadedBoard as b, sortedTickets } from "../store";
import type { Field, Ticket } from "../types";
import { boardPath, isCancelled, isDone, ownerText, points, reportPath, sprintLabel, ticketCount, uniq } from "../tickets";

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
  // Another sprint keeps the owners picked.
  set: (v: string) => router.push({ path: boardPath(v), query: route.query }),
});

// UNASSIGNED stands for tickets with no owner in the owner filter.
const UNASSIGNED = "-";

// picked are the owners whose tickets show, from ?owner=ana,-: none picked
// shows everyone's. It's in the URL, so it stays after a reload or in a link.
const picked = computed(() => {
  const q = route.query.owner;
  return new Set((typeof q === "string" ? q : "").split(",").filter(Boolean));
});

function setPicked(owners: Set<string>) {
  const query = { ...route.query, owner: [...owners].join(",") || undefined };
  router.replace({ query });
}

function toggle(owner: string) {
  const next = new Set(picked.value);
  if (!next.delete(owner)) next.add(owner);
  setPicked(next);
}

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

// Cancelled tickets stay in their sprint, but aren't on its board.
const inSprint = computed(() => sortedTickets.value.filter((t) => t.sprint === sprint.value && !isCancelled(b.value, t.status)));

// tickets are the sprint's tickets the owner filter shows. The columns and the
// counts are of these.
const tickets = computed(() => picked.value.size
  ? inSprint.value.filter((t) => picked.value.has(t.owner || UNASSIGNED))
  : inSprint.value);

// owners are the filter's choices: everyone with tickets in the sprint, and
// anyone picked, so they can be unpicked, then Unassigned.
const owners = computed(() =>
  [...uniq([...inSprint.value.map((t) => t.owner), ...[...picked.value].filter((o) => o !== UNASSIGNED)]), UNASSIGNED]);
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
    return col(key, s, { key, field: "status", to: s }, inOrder(tickets.value.filter((t) => t.status === s)));
  });
  const other = tickets.value.filter((t) => !known.has(t.status));
  if (other.length) cols.push(col("other", "Unknown status", null, inOrder(other)));
  return cols;
});

useSelection(() => columns.value.map((c) => c.tickets));

// sprintTargets are the sprints in the select other than this one, which a
// card can be dropped on even when they have no tickets. Closed sprints
// aren't in the select, except the one shown, which isn't a target.
const sprintTargets = computed(() =>
  options.value
    .filter(([v]) => v !== sprint.value)
    .map(([v]): Target & { label: string } => ({ key: "sprint:" + v, field: "sprint", to: v, label: sprintLabel(v) })));

// over is the drop target under a drag, to highlight it, and line where in its
// list the drop would land.
const over = ref("");
const line = ref(-1);

// slotFor is where a drop of cards on the element of a target lands in list. A
// sprint has no list here, so no place is chosen, and the server picks one. It's
// null where the cards already are.
function slotFor(e: DragEvent, cards: Ticket[], list?: Ticket[]) {
  if (!list) return { index: -1, after: null, before: null };
  return slotForAll(list, middles(e.currentTarget as Element, ".card"), e.clientY, cards);
}

function dragOver(e: DragEvent, target: Target | null, list?: Ticket[]) {
  if (!dragging.value || !target) return; // not a drop target for this card
  const slot = slotFor(e, dragged.value, list);
  if (!slot) {
    if (over.value === target.key) over.value = "";
    return;
  }
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
  over.value = target.key;
  line.value = slot.index;
}

function dragLeave(e: DragEvent, target: Target | null) {
  const into = e.relatedTarget as Node | null;
  if (target && over.value === target.key && !(into && (e.currentTarget as Node).contains(into))) over.value = "";
}

// drop clears the drag here as well as on dragend: a status move redraws the
// card in another column, so its dragend may not fire. Several cards dropped on a
// sprint are sent there, as the menu sends them.
function drop(e: DragEvent, target: Target | null, list?: Ticket[]) {
  const t = dragging.value;
  if (!t || !target) return;
  const cards = dragged.value;
  const slot = slotFor(e, cards, list);
  e.preventDefault();
  dragging.value = null;
  over.value = "";
  if (!slot) return;
  if (cards.length === 1) {
    const to = { status: t.status, sprint: t.sprint, [target.field]: target.to };
    placeTicket(t, { to, list: "column", after: slot.after, before: slot.before });
  } else if (target.field === "sprint") {
    const { sent, where } = sendTo(cards, target.to);
    placeTickets(sent, where);
  } else {
    const sent = cards.map((c) => ({ ticket: c, to: { status: target.to, sprint: c.sprint } }));
    placeTickets(sent, { list: "column", after: slot.after, before: slot.before });
  }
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
    <div class="owner-filter" role="group" aria-label="Show the tickets of">
      <button v-for="o in owners" :key="o" type="button" class="owner-pick" :class="{ on: picked.has(o) }"
        :aria-pressed="picked.has(o)" :aria-label="o === UNASSIGNED ? 'Unassigned' : ownerText(o)" @click="toggle(o)">
        <Avatar :owner="o === UNASSIGNED ? '' : o" />
      </button>
      <button v-if="picked.size" type="button" class="clear" @click="setPicked(new Set())">Clear</button>
    </div>
    <SyncReasons />
  </div>
  <div v-if="sprintTargets.length" class="sprint-targets" :class="{ dragging }">
    <span class="muted">Drop a card here to move it to</span>
    <div v-for="s in sprintTargets" :key="s.key" class="sprint-target" :class="{ over: over === s.key }"
      @dragover="dragOver($event, s)" @dragleave="dragLeave($event, s)" @drop="drop($event, s)">
      {{ s.label }}
    </div>
  </div>
  <MoveNotices />
  <div class="columns">
    <section v-for="c in columns" :key="c.key" class="column" :class="{ other: !c.target, over: over === c.key }"
      @dragover="dragOver($event, c.target, c.tickets)" @dragleave="dragLeave($event, c.target)" @drop="drop($event, c.target, c.tickets)">
      <h2>
        {{ c.title }}<span class="count">{{ c.tickets.length + (c.points ? " · " + c.points + " pts" : "") }}</span>
      </h2>
      <template v-if="c.tickets.length">
        <TicketCard v-for="(t, i) in c.tickets" :key="t.path" :ticket="t" :list="c.tickets"
          :class="over === c.key ? dropClass(line, i, c.tickets.length) : undefined" />
      </template>
      <p v-else class="empty">No tickets</p>
    </section>
  </div>
  <SelectionMenu list="column" />
</template>
