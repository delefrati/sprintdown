<script setup lang="ts">
import { computed, ref } from "vue";
import { RouterLink, useRoute, useRouter } from "vue-router";
import SyncReasons from "../components/SyncReasons.vue";
import Avatar from "../components/Avatar.vue";
import TicketCard from "../components/TicketCard.vue";
import MoveNotices from "../components/MoveNotices.vue";
import SelectionMenu from "../components/SelectionMenu.vue";
import SprintActions from "../components/SprintActions.vue";
import SprintStrip from "../components/SprintStrip.vue";
import { dragged, dragging, dropClass, middles, placeTicket, placeTickets, slotForAll } from "../moves";
import { useBoardScroll } from "../boardScroll";
import { useSelection } from "../selection";
import { inOrder, loadedBoard as b, names, sortedTickets } from "../store";
import type { Ticket } from "../types";
import { boardPath, epicChoices, inNoList, isClosedSprint, isDone, matchesEpic, matchesSearch, ownerText, points, reportPath, searchWords, sprintChoices, ticketCount, uniq } from "../tickets";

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
  // Another sprint keeps the filters.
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

// q and epic are the search and the epic filter, from ?q= and ?epic=, with the
// List's names, so going from one view to the other keeps them.
const queryText = (k: string) => {
  const v = route.query[k];
  return typeof v === "string" ? v : "";
};
const q = computed(() => queryText("q"));
const epic = computed(() => queryText("epic"));

// setFilter changes one filter in the URL, replacing it, so typing a search
// doesn't make one history entry per key.
function setFilter(k: "q" | "epic", v: string) {
  router.replace({ query: { ...route.query, [k]: v || undefined } });
}

const filtering = computed(() => !!(picked.value.size || q.value || epic.value));

// clear clears every filter, and keeps anything else in the URL.
function clear() {
  router.replace({ query: { ...route.query, owner: undefined, q: undefined, epic: undefined } });
}

function toggle(owner: string) {
  const next = new Set(picked.value);
  if (!next.delete(owner)) next.add(owner);
  setPicked(next);
}

const options = computed(() => sprintChoices(b.value, sprint.value));

// A closed sprint can be looked at here, but its cards don't move, so what it
// delivered doesn't change by accident. The ticket page and the server still can.
const closed = computed(() => isClosedSprint(b.value, sprint.value));

// Cancelled tickets stay in their sprint, but aren't on its board, and an epic is
// never on one, even if it says it's in the sprint.
const inSprint = computed(() => sortedTickets.value.filter((t) => t.sprint === sprint.value && !inNoList(b.value, t)));

// tickets are the sprint's tickets the filters show: the owners picked, the
// epic and the search. The columns and the counts are of these.
const tickets = computed(() => {
  const words = searchWords(q.value);
  return inSprint.value.filter((t) => (!picked.value.size || picked.value.has(t.owner || UNASSIGNED))
    && matchesEpic(t, epic.value) && matchesSearch(t, words));
});

// epics are the epic filter's choices: the epics of the sprint's tickets, and
// the one picked, so another sprint still shows it.
const epics = computed(() => {
  const choices = epicChoices(inSprint.value);
  return choices.some(([v]) => v === epic.value) ? choices : [...choices, [epic.value, epic.value] as [string, string]];
});

// owners are the filter's choices: everyone with tickets in the sprint, and
// anyone picked, so they can be unpicked, then Unassigned.
const owners = computed(() =>
  [...uniq([...inSprint.value.map((t) => t.owner), ...[...picked.value].filter((o) => o !== UNASSIGNED)]), UNASSIGNED]);
const sp = computed(() => b.value.sprints.find((s) => String(s.number) === sprint.value));
const done = computed(() => tickets.value.filter((t) => isDone(b.value, t.status)));

// Target is a status column a card can be dropped on.
interface Target {
  key: string;
  to: string;
}

// One column per status, plus one for statuses that aren't configured, which
// isn't a drop target, and nor is any column of a closed sprint. Keys are prefixed, so a status named "other" can't
// clash with that column.
const columns = computed(() => {
  const known = new Set(b.value.statuses);
  const col = (key: string, title: string, target: Target | null, ts: Ticket[]) =>
    ({ key, title, target, tickets: ts, points: points(ts) });
  const cols = b.value.statuses.map((s) => {
    const key = "status:" + s;
    return col(key, s, closed.value ? null : { key, to: s }, inOrder(tickets.value.filter((t) => t.status === s)));
  });
  const other = tickets.value.filter((t) => !known.has(t.status));
  if (other.length) cols.push(col("other", "Unknown status", null, inOrder(other)));
  return cols;
});

useSelection(() => columns.value.map((c) => c.tickets));

// box is the columns' scroll box, sized to the window (see boardScroll.ts).
const box = ref<HTMLElement | null>(null);
useBoardScroll(box);

// over is the drop target under a drag, to highlight it, and line where in its
// list the drop would land.
const over = ref("");
const line = ref(-1);

// slotFor is where a drop of cards on the element of a target lands in list. It's
// null where the cards already are.
function slotFor(e: DragEvent, cards: Ticket[], list: Ticket[]) {
  return slotForAll(list, middles(e.currentTarget as Element, ".card"), e.clientY, cards);
}

function dragOver(e: DragEvent, target: Target | null, list: Ticket[]) {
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
// card in another column, so its dragend may not fire.
function drop(e: DragEvent, target: Target | null, list: Ticket[]) {
  const t = dragging.value;
  if (!t || !target) return;
  const cards = dragged.value;
  const slot = slotFor(e, cards, list);
  e.preventDefault();
  dragging.value = null;
  over.value = "";
  if (!slot) return;
  if (cards.length === 1) {
    placeTicket(t, { to: { status: target.to, sprint: t.sprint }, list: "column", after: slot.after, before: slot.before });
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
    <div class="board-filters">
      <input type="search" name="q" placeholder="Search ID, title, text…" aria-label="Search"
        :value="q" @input="setFilter('q', ($event.target as HTMLInputElement).value)">
      <select name="epic" aria-label="Epic" :value="epic" @change="setFilter('epic', ($event.target as HTMLSelectElement).value)">
        <option v-for="[v, text] in epics" :key="v" :value="v">{{ text }}</option>
      </select>
      <div class="owner-filter" role="group" aria-label="Show the tickets of">
        <button v-for="o in owners" :key="o" type="button" class="owner-pick" :class="{ on: picked.has(o) }"
          :aria-pressed="picked.has(o)" :aria-label="o === UNASSIGNED ? 'Unassigned' : ownerText(o, names)" @click="toggle(o)">
          <Avatar :owner="o === UNASSIGNED ? '' : o" />
        </button>
      </div>
      <button v-if="filtering" type="button" class="clear" @click="clear">Clear</button>
    </div>
    <SyncReasons />
    <SprintActions :sprint="sprint" />
  </div>
  <SprintStrip v-if="!closed" :except="sprint" />
  <MoveNotices />
  <div ref="box" class="columns">
    <section v-for="c in columns" :key="c.key" class="column" :class="{ other: c.key === 'other', over: over === c.key }"
      @dragover="dragOver($event, c.target, c.tickets)" @dragleave="dragLeave($event, c.target)" @drop="drop($event, c.target, c.tickets)">
      <h2>
        {{ c.title }}<span class="count">{{ c.tickets.length + (c.points ? " · " + c.points + " pts" : "") }}</span>
      </h2>
      <template v-if="c.tickets.length">
        <TicketCard v-for="(t, i) in c.tickets" :key="t.path" :ticket="t" :list="c.tickets" :read-only="closed"
          :class="over === c.key ? dropClass(line, i, c.tickets.length) : undefined" />
      </template>
      <p v-else class="empty">{{ filtering ? "No tickets match these filters" : "No tickets" }}</p>
    </section>
  </div>
  <SelectionMenu list="column" />
</template>
