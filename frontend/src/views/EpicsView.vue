<script setup lang="ts">
// EpicsView is the epic report: every epic with its tickets and points, and
// the sprints it spans, or, for the epic in the URL, its burn-up, its open
// tickets and the ones that are blocked. It's built from the tickets'
// history, so it shows only what's pushed.
import { computed, shallowRef } from "vue";
import { RouterLink, useRoute, useRouter } from "vue-router";
import EpicPill from "../components/EpicPill.vue";
import PrintButton from "../components/PrintButton.vue";
import ReportActions from "../components/ReportActions.vue";
import SprintToolbar from "../components/SprintToolbar.vue";
import StatusTag from "../components/StatusTag.vue";
import StepChart from "../components/StepChart.vue";
import TicketLinks from "../components/TicketLinks.vue";
import { burnupLines } from "../charts";
import { epicAliases, epicRange, epics, epicSeries, type Epic } from "../epics";
import { historyBlocker } from "../sprintPage";
import { loadedBoard as b, useHistory } from "../store";
import { epicPath, points, sprintLabel, ticketCount, ticketPath } from "../tickets";

const route = useRoute();
const router = useRouter();
const { history, error, now } = useHistory();

const all = computed(() => (history.value ? epics(b.value, history.value) : []));
const waiting = computed(() => historyBlocker(history.value, error.value));

// epic is the one in the URL, "" for the list, by its name now, as a link from
// before a rename has the old one. Choosing another opens it.
const epic = computed({
  get: () => {
    const name = typeof route.params.epic === "string" ? route.params.epic : "";
    return (history.value && epicAliases(history.value).get(name)) || name;
  },
  set: (v: string) => router.push(epicPath(v)),
});
const range = computed(() => (history.value && epic.value ? epicRange(history.value, epic.value, now.value) : null));
// shown is the epic in the URL, also when no ticket is in it any more but
// some was: it then has only its burn-up.
const shown = computed((): Epic | undefined => {
  if (!epic.value) return undefined;
  const found = all.value.find((e) => e.name === epic.value);
  if (found || !range.value) return found;
  return { name: epic.value, tickets: [], points: 0, donePoints: 0, doneTickets: 0, sprints: [] };
});

// options are every epic, after the list, and the one in the URL.
const options = computed(() => {
  const opts: [string, string][] = [["", "All epics"], ...all.value.filter((e) => e.name).map((e): [string, string] => [e.name, e.name])];
  if (epic.value && !all.value.some((e) => e.name === epic.value)) opts.splice(1, 0, [epic.value, epic.value]);
  return opts;
});

const burnup = computed(() =>
  burnupLines(history.value && range.value ? epicSeries(b.value, history.value, epic.value, range.value) : []));

// sections are the epic's open tickets that can start, and those blocked.
const sections = computed(() => {
  const ts = shown.value?.tickets ?? [];
  const blocked = ts.filter((t) => t.waitsOn.length);
  return [
    { key: "open", title: "Open", about: "", waits: false, rows: ts.filter((t) => !t.done && !t.waitsOn.length), none: "No open tickets that can start." },
    {
      key: "blocked", title: "Blocked", waits: true, rows: blocked, none: "Nothing is blocked.",
      about: "Open tickets that depend on something that isn't done or cancelled" + (blocked.length ? ", " + pointCount(points(blocked)) + "." : "."),
    },
  ];
});

// actionError says when a module's button failed.
const actionError = shallowRef("");
const pointCount = (n: number) => n + (n === 1 ? " point" : " points");
const spans = (sprints: string[]) => sprints.map(sprintLabel).join(", ") || "—";
</script>

<template>
  <h1 class="print-only">{{ epic ? "Epic report: " + epic : "Epic report" }}</h1>
  <SprintToolbar v-model="epic" :options="options" label="Epic">
    <template v-if="shown" #info>
      <EpicPill :label="shown.name" />
      <span class="muted">
        {{ shown.doneTickets }} of {{ ticketCount(shown.tickets.length) }} · {{ shown.donePoints }} of {{ shown.points }} points done
      </span>
      <span class="muted">{{ spans(shown.sprints) }}</span>
      <span v-if="shown.ticket" class="epic-ticket">
        <RouterLink :to="ticketPath(shown.ticket.id)">{{ shown.ticket.id }}</RouterLink>
        <StatusTag :status="shown.ticket.status" />
      </span>
    </template>
    <div v-if="!waiting && (!epic || shown)" class="toolbar-end">
      <ReportActions v-if="shown && epic" v-model:error="actionError" :report="{ kind: 'epic', epic }" />
      <PrintButton />
    </div>
  </SprintToolbar>
  <p v-if="actionError" class="banner error">{{ actionError }}</p>
  <p v-if="waiting" :class="{ muted: waiting.muted }">{{ waiting.text }}</p>

  <div v-else-if="!epic" class="report">
    <table v-if="all.length" class="tickets epics">
      <thead><tr><th>Epic</th><th>Ticket</th><th>Tickets done</th><th>Points done</th><th>Sprints</th></tr></thead>
      <tbody>
        <tr v-for="e in all" :key="e.name">
          <td>
            <RouterLink v-if="e.name" :to="epicPath(e.name)"><EpicPill :label="e.name" /></RouterLink>
            <span v-else class="muted">No epic</span>
          </td>
          <td class="epic-ticket">
            <template v-if="e.ticket">
              <RouterLink :to="ticketPath(e.ticket.id)">{{ e.ticket.id }}</RouterLink>
              <StatusTag :status="e.ticket.status" />
            </template>
          </td>
          <td class="num">{{ e.doneTickets }} of {{ e.tickets.length }}</td>
          <td class="num">{{ e.donePoints }} of {{ e.points }}</td>
          <td>{{ spans(e.sprints) }}</td>
        </tr>
      </tbody>
    </table>
    <p v-else class="muted">No tickets yet.</p>
  </div>

  <p v-else-if="!shown">No ticket has been in the epic {{ epic }}. <RouterLink :to="epicPath('')">All epics</RouterLink></p>

  <div v-else class="report">
    <section>
      <h2>Burn-up</h2>
      <p class="muted">Points in the epic, and points done, since a ticket was first in it. Tickets without points count as 0.</p>
      <StepChart v-if="range" :label="'Burn-up of the epic ' + epic" :range="range" :lines="burnup" />
    </section>

    <section v-for="s in sections" :key="s.key" :class="s.key">
      <h2>{{ s.title }}</h2>
      <p v-if="s.about" class="muted">{{ s.about }}</p>
      <table v-if="s.rows.length" class="tickets">
        <thead><tr><th>Ticket</th><th>Status</th><th>Sprint</th><th>Points</th><th v-if="s.waits">Waits on</th></tr></thead>
        <tbody>
          <tr v-for="t in s.rows" :key="t.path">
            <td><RouterLink :to="ticketPath(t.id)">{{ t.id }}</RouterLink> {{ t.title }}</td>
            <td><StatusTag :status="t.status" /></td>
            <td>{{ sprintLabel(t.sprint) }}</td>
            <td class="num">{{ t.points }}</td>
            <td v-if="s.waits"><TicketLinks :ids="t.waitsOn" /></td>
          </tr>
        </tbody>
      </table>
      <p v-else class="muted">{{ s.none }}</p>
    </section>
  </div>
</template>
