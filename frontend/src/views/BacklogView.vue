<script setup lang="ts">
import { computed } from "vue";
import { RouterLink, useRoute, useRouter, type LocationQueryRaw } from "vue-router";
import StatusTag from "../components/StatusTag.vue";
import { loadedBoard as b, sortedTickets } from "../store";
import type { Ticket } from "../types";
import Avatar from "../components/Avatar.vue";
import { ownerText, points, searchText, sprintLabel, ticketPath, uniq } from "../tickets";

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
    status: [["", "Any status"], ...uniq([...b.value.statuses, ...ts.map((t) => t.status)]).map((s): [string, string] => [s, s])],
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
  if (status && t.status !== status) return false;
  if (owner === "-" ? t.owner : owner && t.owner !== owner) return false;
  if (epic === "-" ? t.epic : epic && t.epic !== epic) return false;
  return words.every((w) => searchText(t).includes(w));
}

const results = computed(() => {
  const words = f.value.q.toLowerCase().split(/\s+/).filter(Boolean);
  return sortedTickets.value.filter((t) => matches(t, words));
});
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
  <p class="muted summary">{{ results.length }} of {{ b.tickets.length }} tickets · {{ points(results) }} points</p>
  <table class="tickets">
    <thead>
      <tr><th v-for="h in HEADERS" :key="h">{{ h }}</th></tr>
    </thead>
    <tbody>
      <template v-if="results.length">
        <tr v-for="t in results" :key="t.path">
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
</template>
