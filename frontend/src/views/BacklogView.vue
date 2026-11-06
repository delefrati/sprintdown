<script setup lang="ts">
import { computed, ref } from "vue";
import { RouterLink, useRoute, useRouter, type LocationQueryRaw } from "vue-router";
import MoveNotices from "../components/MoveNotices.vue";
import StatusTag from "../components/StatusTag.vue";
import SelectionMenu from "../components/SelectionMenu.vue";
import { dragged, dragging, dropClass, middles, onDragStart, placeTicket, placeTickets, slotForAll } from "../moves";
import { openMenu, selectClick, selected, useSelection } from "../selection";
import { inOrder, loadedBoard as b, pending, sortedTickets } from "../store";
import type { Ticket } from "../types";
import Avatar from "../components/Avatar.vue";
import { isCancelled, ownerText, points, searchText, sprintLabel, ticketPath, uniq } from "../tickets";

const route = useRoute();
const router = useRouter();

// The filters live in the URL's query, so a reload or a shared link keeps them.
const DEFAULTS = { sprint: "backlog", status: "", owner: "", epic: "", q: "" };
type Filter = keyof typeof DEFAULTS;
type Select = Exclude<Filter, "q">;
const SELECTS: [Select, string][] = [["sprint", "Sprint"], ["status", "Status"], ["owner", "Owner"], ["epic", "Epic"]];
const HEADERS = ["ID", "Title", "Status", "Sprint", "Owner", "Points", "Epic", "Depends on"];

function fromURL(k: Filter): string {
  const v = route.query[k];
  const first = Array.isArray(v) ? v[0] : v;
  if (first === undefined) return DEFAULTS[k];
  return first ?? ""; // a key with no value, as in ?status
}

// closed says whether option v of select k is a closed sprint, which the
// Sprint filter lists in a group of its own, after the others.
const closedSprints = computed(() =>
  new Set(b.value.sprints.filter((s) => s.state === "closed").map((s) => String(s.number))));
const closed = (k: Select, v: string) => k === "sprint" && closedSprints.value.has(v);

const options = computed((): Record<Select, [string, string][]> => {
  const ts = b.value.tickets;
  return {
    sprint: [["backlog", "Backlog"], ["all", "All sprints"],
      ...b.value.sprints.map((s): [string, string] => [String(s.number), sprintLabel(String(s.number))])],
    status: [["", b.value.cancelled_statuses.length ? "Not cancelled" : "Any status"],
      ...uniq([...b.value.statuses, ...b.value.cancelled_statuses, ...ts.map((t) => t.status)]).map((s): [string, string] => [s, s])],
    owner: [["", "Anyone"], ["-", "Unassigned"], ...uniq(ts.map((t) => t.owner)).map((o): [string, string] => [o, ownerText(o)])],
    epic: [["", "Any epic"], ["-", "No epic"], ...uniq(ts.map((t) => t.epic)).map((e): [string, string] => [e, e])],
  };
});

// f is the filters in effect. A value from the URL that no longer exists
// falls back to the select's first option.
const f = computed((): Record<Filter, string> => {
  const pick = (k: Select) => {
    const v = fromURL(k);
    const opts = options.value[k];
    return opts.some(([o]) => o === v) ? v : opts[0]![0];
  };
  return { ...Object.fromEntries(SELECTS.map(([k]) => [k, pick(k)])), q: fromURL("q") } as Record<Filter, string>;
});

// set changes one filter. It replaces the URL rather than adding to the
// history, so typing a search doesn't make one entry per key.
function set(k: Filter, v: string) {
  const next = { ...f.value, [k]: v };
  const query: LocationQueryRaw = {};
  for (const key of Object.keys(DEFAULTS) as Filter[]) {
    if (next[key] !== DEFAULTS[key]) query[key] = next[key];
  }
  router.replace({ path: "/backlog", query });
}

function value(e: Event): string {
  return (e.target as HTMLInputElement | HTMLSelectElement).value;
}

function matches(t: Ticket, words: string[]): boolean {
  const { sprint, status, owner, epic } = f.value;
  if (sprint !== "all" && t.sprint !== sprint) return false;
  // Cancelled tickets only show when their status is picked.
  if (status ? t.status !== status : isCancelled(b.value, t.status)) return false;
  if (owner === "-" ? t.owner : owner && t.owner !== owner) return false;
  if (epic === "-" ? t.epic : epic && t.epic !== epic) return false;
  return words.every((w) => searchText(t).includes(w));
}

// One sprint is one list, in its order. Tickets from all sprints are in no
// list together, so they're in ID order.
const results = computed(() => {
  const words = f.value.q.toLowerCase().split(/\s+/).filter(Boolean);
  const list = sortedTickets.value.filter((t) => matches(t, words));
  return f.value.sprint === "all" ? list : inOrder(list);
});

// The backlog's rows can be dragged to a place in it. Cancelled tickets have no
// place in a list (see placeList on the server).
const orderable = computed(() => f.value.sprint === "backlog");
const canDrag = (t: Ticket) => orderable.value && !!t.id && !pending.has(t.id) && !isCancelled(b.value, t.status);

// Only rows that can be dragged can be selected.
const selectable = computed(() => (orderable.value ? results.value.filter((t) => !isCancelled(b.value, t.status)) : []));
useSelection(() => [selectable.value]);
const canSelect = (t: Ticket) => selectable.value.includes(t);

function rowClick(e: MouseEvent, t: Ticket) {
  if (canSelect(t)) selectClick(e, t, selectable.value);
}

function rowMenu(e: MouseEvent, t: Ticket) {
  if (canSelect(t)) openMenu(e, t);
}

// line is where in the list a drop would land, -1 for nowhere.
const line = ref(-1);

function slotFor(e: DragEvent, cards: Ticket[]) {
  return slotForAll(results.value, middles(e.currentTarget as Element, "tr"), e.clientY, cards);
}

function dragOver(e: DragEvent) {
  if (!dragging.value || !orderable.value) return;
  const slot = slotFor(e, dragged.value);
  line.value = slot ? slot.index : -1;
  if (!slot) return;
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
}

function dragLeave(e: DragEvent) {
  const into = e.relatedTarget as Node | null;
  if (!(into && (e.currentTarget as Node).contains(into))) line.value = -1;
}

function drop(e: DragEvent) {
  const t = dragging.value;
  if (!t || !orderable.value) return;
  const cards = dragged.value;
  const slot = slotFor(e, cards);
  e.preventDefault();
  dragging.value = null;
  line.value = -1;
  if (!slot) return;
  if (cards.length === 1) {
    placeTicket(t, { to: { status: t.status, sprint: t.sprint }, list: "sprint", after: slot.after, before: slot.before });
  } else {
    const sent = cards.map((c) => ({ ticket: c, to: { status: c.status, sprint: c.sprint } }));
    placeTickets(sent, { list: "sprint", after: slot.after, before: slot.before });
  }
}

function dragEnd() {
  dragging.value = null;
  line.value = -1;
}
</script>

<template>
  <div class="toolbar">
    <input type="search" name="q" placeholder="Search ID, title, text…" aria-label="Search"
      :value="f.q" @input="set('q', value($event))">
    <select v-for="[k, label] in SELECTS" :key="k" :name="k" :aria-label="label"
      :value="f[k]" @change="set(k, value($event))">
      <option v-for="[v, text] in options[k].filter(([v]) => !closed(k, v))" :key="v" :value="v">{{ text }}</option>
      <optgroup v-if="options[k].some(([v]) => closed(k, v))" label="Closed sprints">
        <option v-for="[v, text] in options[k].filter(([v]) => closed(k, v))" :key="v" :value="v">{{ text }}</option>
      </optgroup>
    </select>
    <!-- The plain backlog URL brings back the defaults. -->
    <button type="button" @click="router.push('/backlog')">Clear</button>
  </div>
  <MoveNotices />
  <p class="muted summary">{{ results.length }} of {{ b.tickets.length }} tickets · {{ points(results) }} points</p>
  <table class="tickets">
    <thead>
      <tr><th v-for="h in HEADERS" :key="h">{{ h }}</th></tr>
    </thead>
    <tbody @dragover="dragOver" @dragleave="dragLeave" @drop="drop">
      <template v-if="results.length">
        <tr v-for="(t, i) in results" :key="t.path" :class="[dropClass(line, i, results.length), { pending: pending.has(t.id), selected: selected.has(t.id) }]"
          :draggable="canDrag(t) ? 'true' : undefined" @click="rowClick($event, t)" @contextmenu="rowMenu($event, t)"
          @dragstart="onDragStart($event, t)" @dragend="dragEnd">
          <td class="id">
            <RouterLink v-if="t.id" :to="ticketPath(t.id)">{{ t.id }}</RouterLink>
            <template v-else>{{ t.path }}</template>
          </td>
          <td>{{ t.title }}</td>
          <td><StatusTag :status="t.status" /></td>
          <td>{{ sprintLabel(t.sprint) }}</td>
          <td><span v-if="t.owner" class="who"><Avatar :owner="t.owner" /> {{ ownerText(t.owner) }}</span></td>
          <td class="num">{{ t.points ?? "" }}</td>
          <td>{{ t.epic }}</td>
          <td>
            <template v-for="(d, i) in t.depends_on" :key="i">{{ i ? ", " : "" }}<RouterLink :to="ticketPath(d)">{{ d }}</RouterLink></template>
          </td>
        </tr>
      </template>
      <tr v-else><td colspan="8" class="empty">No tickets match these filters</td></tr>
    </tbody>
  </table>
  <SelectionMenu list="sprint" />
</template>
