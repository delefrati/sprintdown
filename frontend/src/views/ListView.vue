<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { RouterLink, useRoute, useRouter, type LocationQueryRaw } from "vue-router";
import MoveNotices from "../components/MoveNotices.vue";
import StatusTag from "../components/StatusTag.vue";
import SelectionMenu from "../components/SelectionMenu.vue";
import SprintStrip from "../components/SprintStrip.vue";
import { dragged, dragging, dropClass, dropOnSprint, middles, onDragStart, placeTicket, placeTickets, slotForAll } from "../moves";
import { openMenu, selectClick, selected, useSelection } from "../selection";
import { filterFields, inOrder, isWaiting, loadedBoard as b, names, pending, sortedTickets } from "../store";
import type { Ticket } from "../types";
import Avatar from "../components/Avatar.vue";
import EpicPill from "../components/EpicPill.vue";
import ExportDialog from "../components/ExportDialog.vue";
import { epicChoices, inNoList, isCancelled, isClosedSprint, isEpic, matchesSearch, ownerText, pointCount, points, searchWords, sprintChoices, ticketCount, ticketPath, uniq } from "../tickets";
import { choices, passes, pickCount, picksOf, readAll, toggled, UNASSIGNED, valueOf, WAITING_CHOICES, withPicks, type PickKey, type Picks } from "../filters";
import FilterControl, { type Group } from "../components/FilterControl.vue";

const route = useRoute();
const router = useRouter();

// The filters live in the URL's query, so a reload or a shared link keeps them.
// The scope is what to look at: a preset, one sprint, or the backlog. The
// values picked of each filter are in the Filter panel (see filters.ts).
const DEFAULTS = { scope: "open", q: "" };
type Field = keyof typeof DEFAULTS;
const HEADERS = ["ID", "Title", "Status", "Owner", "Points", "Epic", "Depends on"];
const PRESETS = new Set(["open", "all"]);

function fromURL(k: Field): string {
  const v = route.query[k];
  const first = Array.isArray(v) ? v[0] : v;
  if (first === undefined) return DEFAULTS[k];
  return first ?? ""; // a key with no value, as in ?q
}

// work is every ticket but the epics, which aren't work in a sprint.
const work = computed(() => b.value.tickets.filter((t) => !isEpic(t)));

// scopes are the scope's choices: the presets, then the board's.
const scopes = computed((): [string, string][] => {
  // A sprint the sprints file doesn't have is a choice while its tickets are there.
  const scope = fromURL("scope");
  const shown = work.value.some((t) => t.sprint === scope) ? scope : "backlog";
  return [["open", "Open"], ["all", "All"], ...sprintChoices(b.value, shown)];
});

// groups are the Filter panel's, with every value the tickets have, and every
// status, so a cancelled one can be picked before any ticket has it. The team's
// own fields are under More.
const groups = computed((): Group[] => {
  const ts = work.value;
  return [
    {
      key: "status",
      options: uniq([...b.value.statuses, ...b.value.cancelled_statuses, ...ts.map((t) => t.status)]).map((s): [string, string] => [s, s]),
      none: b.value.cancelled_statuses.length ? "all but cancelled" : undefined,
    },
    { key: "owner", options: [[UNASSIGNED, "Unassigned"], ...uniq(ts.map((t) => t.owner)).map((o): [string, string] => [o, ownerText(o, names.value)])] },
    { key: "epic", options: epicChoices(ts) },
    { key: "points", options: choices(ts, "points", "No points") },
    { key: "waiting", options: WAITING_CHOICES },
    ...filterFields.value.map((k): Group => ({ key: k, more: true, options: choices(ts, k) })),
  ];
});

// scope is the scope in effect: one that no longer exists falls back to Open.
const scope = computed(() => {
  const v = fromURL("scope");
  return scopes.value.some(([o]) => o === v) ? v : DEFAULTS.scope;
});
const q = computed(() => fromURL("q"));

// picks are the values in the URL that the panel offers. One that no longer
// exists is left out.
const picks = computed((): Picks => {
  const raw = readAll(route.query, groups.value.map((g) => g.key));
  return Object.fromEntries(groups.value.map((g) => {
    const have = new Set(g.options.map(([v]) => v));
    return [g.key, picksOf(raw, g.key).filter((v) => have.has(v))];
  }));
});

// go writes the filters to the URL. It replaces the URL rather than adding to
// the history, so typing a search doesn't make one entry per key.
function go(next: { scope?: string; q?: string; picks?: Picks }) {
  const sc = next.scope ?? scope.value, text = next.q ?? q.value, p = next.picks ?? picks.value;
  let query: LocationQueryRaw = {};
  if (sc !== DEFAULTS.scope) query.scope = sc;
  for (const g of groups.value) query = withPicks(query, g.key, picksOf(p, g.key));
  if (text) query.q = text;
  for (const k of Object.keys(query)) if (query[k] === undefined) delete query[k];
  router.replace({ path: "/list", query });
}

function togglePick(key: PickKey, v: string) {
  go({ picks: { ...picks.value, [key]: toggled(picksOf(picks.value, key), v) } });
}

function value(e: Event): string {
  return (e.target as HTMLInputElement | HTMLSelectElement).value;
}

// Cancelled tickets only show when their status is picked.
function matches(t: Ticket, words: string[]): boolean {
  if (isEpic(t)) return false;
  if (!picksOf(picks.value, "status").length && isCancelled(b.value, t.status)) return false;
  return passes(t, picks.value, valueOf(isWaiting)) && matchesSearch(t, words);
}

const filtered = computed(() => {
  const words = searchWords(q.value);
  return sortedTickets.value.filter((t) => matches(t, words));
});

// Section is one sprint in the scope, or the backlog, as one list in its order.
interface Section {
  key: string;
  label: string;
  closed: boolean;
  // inFile says it's the backlog or a sprint in the sprints file, so a ticket can
  // be moved to it.
  inFile: boolean;
  rows: Ticket[];
}

// keys are the scope's sections: the sprints in the file's order, then any sprint
// a ticket has that the file doesn't, so it doesn't vanish, then the backlog.
const keys = computed(() => {
  const sc = scope.value;
  if (!PRESETS.has(sc)) return [sc];
  const known = new Set(b.value.sprints.map((s) => String(s.number)));
  const sprints = b.value.sprints.filter((s) => sc === "all" || s.state !== "closed").map((s) => String(s.number));
  const others = [...new Set(filtered.value.map((t) => t.sprint))].filter((v) => !known.has(v) && v !== "backlog");
  return [...sprints, ...others, "backlog"];
});

const sections = computed(() => keys.value.map((key): Section => ({
  key,
  label: new Map(sprintChoices(b.value, key)).get(key)!,
  closed: isClosedSprint(b.value, key),
  inFile: key === "backlog" || b.value.sprints.some((x) => String(x.number) === key),
  rows: inOrder(filtered.value.filter((t) => t.sprint === key)),
})));

const results = computed(() => sections.value.flatMap((s) => s.rows));

// exporting opens the export dialog, which saves the tickets shown, collapsed
// sections too, in the List's order. The file is named for the board and the
// scope, such as shop-sprint-4.csv.
const exporting = ref(false);
const exportName = computed(() => {
  const sc = scope.value;
  const what = /^\d+$/.test(sc) ? `sprint-${sc}` : sc;
  return `${b.value.name || "tickets"}-${what}`.replace(/[^\w.-]+/g, "-") + ".csv";
});
const filtering = computed(() => !!(pickCount(picks.value) || q.value));

// collapsed are the sections folded away, for as long as the page is open.
const collapsed = reactive(new Set<string>());
function toggle(key: string) {
  if (!collapsed.delete(key)) collapsed.add(key);
}

// A row can be dragged to a place in its section. Cancelled tickets have no place
// in a list (see placeList on the server), and a closed sprint's rows don't move.
const movable = (t: Ticket, s: Section) => !s.closed && !!t.id && !inNoList(b.value, t);
const canDrag = (t: Ticket, s: Section) => movable(t, s) && !pending.has(t.id);

// Only rows that can be dragged can be selected, within what's showing.
const selectable = (s: Section) => s.rows.filter((t) => movable(t, s));
useSelection(() => sections.value.filter((s) => !collapsed.has(s.key)).map(selectable));

function rowClick(e: MouseEvent, t: Ticket, s: Section) {
  if (movable(t, s)) selectClick(e, t, selectable(s));
}

// A right-click on a link in the row, its ID or a ticket it depends on, is the
// browser's, whose menu has the link.
function rowMenu(e: MouseEvent, t: Ticket, s: Section) {
  if (movable(t, s) && !(e.target as Element).closest("a")) openMenu(e, t);
}

function rowDrag(e: DragEvent, t: Ticket, s: Section) {
  if (movable(t, s)) onDragStart(e, t);
  else e.preventDefault();
}

// line is where a drop would land: the section, and the place in it. head is the
// section whose header a drag is over.
const line = ref({ key: "", index: -1 });
const head = ref("");

// A closed section takes nothing. One that isn't in the sprints file can reorder
// its own rows, but no ticket can be moved to it.
const takes = (s: Section) => !s.closed && (s.inFile || dragged.value.every((c) => c.sprint === s.key));

// A header takes rows from other sections, with no place chosen.
const headTakes = (s: Section) => !s.closed && s.inFile && dragged.value.some((c) => c.sprint !== s.key);

function headOver(e: DragEvent, s: Section) {
  if (!dragging.value || !headTakes(s)) return;
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
  head.value = s.key;
}

function headLeave(e: DragEvent) {
  const into = e.relatedTarget as Node | null;
  if (!(into && (e.currentTarget as Node).contains(into))) head.value = "";
}

function headDrop(e: DragEvent, s: Section) {
  if (!dragging.value || !headTakes(s)) return;
  const cards = dragged.value;
  e.preventDefault();
  dragEnd();
  dropOnSprint(cards, s.key);
}

function slotFor(e: DragEvent, s: Section, cards: Ticket[]) {
  return slotForAll(s.rows, middles(e.currentTarget as Element, "tr"), e.clientY, cards);
}

function dragOver(e: DragEvent, s: Section) {
  if (!dragging.value || !takes(s)) return;
  const slot = slotFor(e, s, dragged.value);
  line.value = { key: s.key, index: slot ? slot.index : -1 };
  if (!slot) return;
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
}

function dragLeave(e: DragEvent) {
  const into = e.relatedTarget as Node | null;
  if (!(into && (e.currentTarget as Node).contains(into))) line.value = { key: "", index: -1 };
}

function drop(e: DragEvent, s: Section) {
  const t = dragging.value;
  if (!t || !takes(s)) return;
  const cards = dragged.value;
  const slot = slotFor(e, s, cards);
  e.preventDefault();
  dragEnd();
  if (!slot) return;
  if (cards.length === 1) {
    placeTicket(t, { to: { status: t.status, sprint: s.key }, list: "sprint", after: slot.after, before: slot.before });
  } else {
    const sent = cards.map((c) => ({ ticket: c, to: { status: c.status, sprint: s.key } }));
    placeTickets(sent, { list: "sprint", after: slot.after, before: slot.before });
  }
}

function dragEnd() {
  dragging.value = null;
  line.value = { key: "", index: -1 };
  head.value = "";
}
</script>

<template>
  <div class="toolbar">
    <input type="search" name="q" placeholder="Search ID, title, text…" aria-label="Search"
      :value="q" @input="go({ q: value($event) })">
    <select name="scope" aria-label="Scope" :value="scope" @change="go({ scope: value($event) })">
      <option v-for="[v, text] in scopes" :key="v" :value="v">{{ text }}</option>
    </select>
    <FilterControl :groups="groups" :picks="picks" @toggle="togglePick" />
    <!-- The plain list URL brings back the defaults. -->
    <button type="button" class="clear" @click="router.push('/list')">Clear</button>
    <button type="button" class="export" :disabled="!results.length" @click="exporting = true">Export CSV…</button>
  </div>
  <SprintStrip />
  <MoveNotices />
  <p class="muted summary">{{ results.length }} of {{ work.length }} tickets · {{ pointCount(points(results)) }}</p>
  <table class="tickets">
    <thead>
      <tr><th v-for="h in HEADERS" :key="h">{{ h }}</th></tr>
    </thead>
    <template v-for="s in sections" :key="s.key">
      <tbody class="section-head" :class="{ over: head === s.key }" @dragover="headOver($event, s)" @dragleave="headLeave" @drop="headDrop($event, s)">
        <tr>
          <th :colspan="HEADERS.length" scope="rowgroup">
            <button type="button" class="section-toggle" :aria-expanded="!collapsed.has(s.key)" @click="toggle(s.key)">
              <span class="section-name">{{ s.label }}</span>
              <span class="muted section-totals">{{ ticketCount(s.rows.length) }} · {{ pointCount(points(s.rows)) }}</span>
            </button>
          </th>
        </tr>
      </tbody>
      <tbody v-if="!collapsed.has(s.key)" class="rows" @dragover="dragOver($event, s)" @dragleave="dragLeave" @drop="drop($event, s)">
        <template v-if="s.rows.length">
          <tr v-for="(t, i) in s.rows" :key="t.path"
            :class="[line.key === s.key ? dropClass(line.index, i, s.rows.length) : undefined, { pending: pending.has(t.id), selected: selected.has(t.id) }]"
            :draggable="canDrag(t, s) ? 'true' : undefined" @click="rowClick($event, t, s)" @contextmenu="rowMenu($event, t, s)"
            @dragstart="rowDrag($event, t, s)" @dragend="dragEnd">
            <td class="id">
              <RouterLink v-if="t.id" :to="ticketPath(t.id)">{{ t.id }}</RouterLink>
              <template v-else>{{ t.path }}</template>
            </td>
            <td>{{ t.title }}</td>
            <td><StatusTag :status="t.status" /></td>
            <td><span v-if="t.owner" class="who"><Avatar :owner="t.owner" /> {{ ownerText(t.owner, names) }}</span></td>
            <td class="num">{{ t.points ?? "" }}</td>
            <td><EpicPill v-if="t.epic" :label="t.epic" /></td>
            <td>
              <template v-for="(d, j) in t.depends_on" :key="j">{{ j ? ", " : "" }}<RouterLink :to="ticketPath(d)">{{ d }}</RouterLink></template>
            </td>
          </tr>
        </template>
        <tr v-else class="no-tickets" :class="{ over: line.key === s.key }"><td :colspan="HEADERS.length" class="empty">{{ filtering ? "No tickets match these filters" : "No tickets" }}</td></tr>
      </tbody>
    </template>
  </table>
  <SelectionMenu list="sprint" />
  <ExportDialog v-if="exporting" :tickets="results" :file-name="exportName" @done="exporting = false" />
</template>
