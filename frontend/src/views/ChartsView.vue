<script setup lang="ts">
// ChartsView is one sprint's burndown, burn-up and cycle time, and the
// velocity of every sprint so far, from the tickets' history.
import { computed, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import BarChart from "../components/BarChart.vue";
import SprintToolbar from "../components/SprintToolbar.vue";
import StepChart from "../components/StepChart.vue";
import TicketLinks from "../components/TicketLinks.vue";
import { burnupLines, changeTimes, cumulativeFlow, cycleTimes, dayRange, flowStatuses, formatDuration, median, rangeFlow, sprintSeries, velocity, workRange, type Flow } from "../charts";
import { useSprintHistory } from "../sprintPage";
import { loadedBoard as b } from "../store";
import { chartsPath, formatTime, isDone, sprintLabel, ticketCount, ticketPath } from "../tickets";

const { history, now, sprint, sp, range, options, blocker } = useSprintHistory(chartsPath);

const route = useRoute();
const router = useRouter();

// series is the sprint's totals over its whole dates, for the totals and the
// table of changes.
const series = computed(() =>
  history.value && range.value ? sprintSeries(b.value, history.value, sprint.value, range.value) : []);
const last = computed(() => series.value[series.value.length - 1]);

// The burndown, burn-up and cumulative flow show the sprint's whole dates,
// or with ?fit=work, only when it had work: from its first change to its
// last, when the work fits in a small part of the dates.
const wholeFlow = computed(() =>
  history.value && range.value ? cumulativeFlow(b.value, history.value, sprint.value, range.value) : []);
const work = computed(() => (range.value ? workRange(changeTimes(series.value, wholeFlow.value), range.value) : null));
const fitWork = computed(() => route.query.fit === "work" && !!work.value);
const view = computed(() => (fitWork.value ? work.value : range.value));
function fit(toWork: boolean) {
  router.replace({ query: { ...route.query, fit: toWork ? "work" : undefined } });
}
const shown = computed(() =>
  fitWork.value && history.value && view.value ? sprintSeries(b.value, history.value, sprint.value, view.value) : series.value);

const burndown = computed(() => [
  { name: "Remaining", cls: "remaining", points: shown.value.map((p) => ({ time: p.time, value: p.remaining })) },
]);
const burnup = computed(() => burnupLines(shown.value));

// The cumulative flow chart counts tickets or points, as chosen.
const flowBy = ref<"tickets" | "points">("tickets");
const flow = computed(() =>
  fitWork.value && history.value && view.value ? cumulativeFlow(b.value, history.value, sprint.value, view.value) : wholeFlow.value);
// bands are a flow's bands, bottom first, each the running total of the
// statuses up to it, in tickets or points. A status keeps its colour by its
// place in the configured statuses.
function bands(flow: Flow[], by: "tickets" | "points") {
  let below = flow.map(() => 0);
  return flowStatuses(b.value, flow).map((st) => {
    const i = b.value.statuses.indexOf(st);
    below = flow.map((f, j) => below[j]! + (f.statuses[st]?.[by] ?? 0));
    return {
      name: st || "(no status)",
      cls: "band " + (isDone(b.value, st) ? "done" : i < 0 ? "other" : "b" + (i % 4)),
      points: flow.map((f, j) => ({ time: f.time, value: Math.round(below[j]! * 100) / 100 })),
    };
  });
}
const flowLines = computed(() => bands(flow.value, flowBy.value));

// The cumulative flow over days picked, ?from=YYYY-MM-DD&to=YYYY-MM-DD, of
// every ticket, whatever its sprint. It's in the URL, so a link keeps it.
// The days are kept here as they're picked, and the URL follows, so picking
// both quickly keeps both.
const picked = ref({ from: String(route.query.from ?? ""), to: String(route.query.to ?? "") });
const days = computed({
  get: () => picked.value,
  set: (d) => {
    picked.value = d;
    router.replace({ query: { ...route.query, from: d.from || undefined, to: d.to || undefined } });
  },
});
const daysRange = computed(() => dayRange(days.value.from, days.value.to, now.value));
const daysLines = computed(() =>
  history.value && daysRange.value ? bands(rangeFlow(b.value, history.value, daysRange.value), flowBy.value) : []);

// changes is the points where something changed, for the table under the
// charts.
const changes = computed(() => series.value.filter((p) => p.changed.length).map((p) => ({
  ...p,
  when: formatTime(p.time),
  iso: new Date(p.time).toISOString(),
})));

const velocityBars = computed(() => (history.value ? velocity(b.value, history.value, now.value) : []).map((v) => ({
  key: String(v.sprint.number),
  label: sprintLabel(String(v.sprint.number)),
  value: v.points,
  text: `${v.points} pts · ${ticketCount(v.tickets)}`,
  to: chartsPath(String(v.sprint.number)),
  current: String(v.sprint.number) === sprint.value,
})));

const cycles = computed(() =>
  history.value && range.value ? cycleTimes(b.value, history.value, sprint.value, range.value) : { cycles: [], createdDone: [] });
const cycleBars = computed(() => cycles.value.cycles.map((c) => ({
  key: c.path, label: c.id, value: c.done - c.start, text: formatDuration(c.done - c.start), to: ticketPath(c.id),
})));
const cycleMedian = computed(() => median(cycleBars.value.map((c) => c.value)));
</script>

<template>
  <SprintToolbar v-model="sprint" :options="options" :sp="sp">
    <template #info>
      <span v-if="last" class="muted">
        {{ last.doneTickets }} of {{ last.tickets }} tickets · {{ last.done }} of {{ last.scope }} points done
      </span>
    </template>
  </SprintToolbar>
  <p v-if="blocker" :class="{ muted: blocker.muted }">{{ blocker.text }}</p>
  <div v-else-if="range && view" class="charts">
    <p v-if="work" class="fit muted">
      Show
      <span class="toggle" role="group" aria-label="Show">
        <button type="button" :class="{ on: !fitWork }" :aria-pressed="!fitWork" @click="fit(false)">The whole sprint</button>
        <button type="button" :class="{ on: fitWork }" :aria-pressed="fitWork" @click="fit(true)">When it had work</button>
      </span>
    </p>
    <section>
      <h2>Burndown</h2>
      <p class="muted">Points not done yet, out of the points in the sprint. Tickets without points count as 0.</p>
      <StepChart :label="'Burndown of ' + sprintLabel(sprint)" :range="view" :lines="burndown" />
    </section>
    <section>
      <h2>Burn-up</h2>
      <p class="muted">Points in the sprint, and points done.</p>
      <StepChart :label="'Burn-up of ' + sprintLabel(sprint)" :range="view" :lines="burnup" />
    </section>
    <section>
      <h2>Cumulative flow</h2>
      <p class="muted">
        {{ flowBy === "points" ? "Points" : "Tickets" }} in the sprint in each status. A band that widens is work piling up.
        <span class="toggle" role="group" aria-label="Count">
          <button type="button" :class="{ on: flowBy === 'tickets' }" :aria-pressed="flowBy === 'tickets'" @click="flowBy = 'tickets'">Tickets</button>
          <button type="button" :class="{ on: flowBy === 'points' }" :aria-pressed="flowBy === 'points'" @click="flowBy = 'points'">Points</button>
        </span>
      </p>
      <StepChart :label="'Cumulative flow of ' + sprintLabel(sprint)" :range="view" :lines="flowLines" areas />
    </section>
    <details class="chart-data">
      <summary>Changes in {{ sprintLabel(sprint) }} ({{ changes.length }})</summary>
      <table class="tickets">
        <thead><tr><th>When</th><th>Tickets</th><th>Scope</th><th>Done</th><th>Remaining</th></tr></thead>
        <tbody>
          <tr v-for="p in changes" :key="p.time">
            <td><time :datetime="p.iso">{{ p.when }}</time></td>
            <td><TicketLinks :ids="p.changed" /></td>
            <td class="num">{{ p.scope }}</td>
            <td class="num">{{ p.done }}</td>
            <td class="num">{{ p.remaining }}</td>
          </tr>
          <tr v-if="!changes.length"><td colspan="5" class="empty">Nothing changed during the sprint</td></tr>
        </tbody>
      </table>
    </details>
    <section class="days-flow">
      <h2>Cumulative flow over days</h2>
      <p class="muted">
        Every ticket, whatever its sprint, in each status from
        <input type="date" aria-label="From" :value="days.from" @change="days = { ...days, from: ($event.target as HTMLInputElement).value }">
        to
        <input type="date" aria-label="To" :value="days.to" @change="days = { ...days, to: ($event.target as HTMLInputElement).value }">,
        in {{ flowBy }}.
      </p>
      <StepChart v-if="daysRange" :label="'Cumulative flow from ' + days.from + ' to ' + days.to" :range="daysRange" :lines="daysLines" areas />
      <p v-else-if="days.from || days.to" class="muted">Pick a start day before the end day.</p>
      <p v-else class="muted">Pick a start and an end day.</p>
    </section>
    <section>
      <h2>Velocity</h2>
      <p class="muted">Points done in each sprint, as of its end.</p>
      <BarChart label="Velocity per sprint" :bars="velocityBars" />
    </section>
    <section>
      <h2>Cycle time</h2>
      <p class="muted">
        From first leaving {{ b.statuses[0] }} to done, for the tickets done in {{ sprintLabel(sprint) }}.
        <template v-if="cycleMedian !== null">Median {{ formatDuration(cycleMedian) }}.</template>
      </p>
      <BarChart v-if="cycleBars.length" :label="'Cycle time in ' + sprintLabel(sprint)" :bars="cycleBars" />
      <p v-else class="muted">No tickets done yet.</p>
      <p v-if="cycles.createdDone.length" class="muted">
        Created done, so with no cycle time: <TicketLinks :ids="cycles.createdDone" />
      </p>
    </section>
  </div>
</template>
