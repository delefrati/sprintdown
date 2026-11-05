<script setup lang="ts">
// ChartsView is one sprint's burndown, burn-up and cycle time, and the
// velocity of every sprint so far, from the tickets' history.
import { computed, ref } from "vue";
import BarChart from "../components/BarChart.vue";
import SprintToolbar from "../components/SprintToolbar.vue";
import StepChart from "../components/StepChart.vue";
import TicketLinks from "../components/TicketLinks.vue";
import { cumulativeFlow, cycleTimes, flowStatuses, formatDuration, median, sprintSeries, velocity } from "../charts";
import { useSprintHistory } from "../sprintPage";
import { loadedBoard as b } from "../store";
import { chartsPath, formatTime, isDone, sprintLabel, ticketCount, ticketPath } from "../tickets";

const { history, now, sprint, sp, range, options, blocker } = useSprintHistory(chartsPath);

const series = computed(() =>
  history.value && range.value ? sprintSeries(b.value, history.value, sprint.value, range.value) : []);
const last = computed(() => series.value[series.value.length - 1]);

const burndown = computed(() => [
  { name: "Remaining", cls: "remaining", points: series.value.map((p) => ({ time: p.time, value: p.remaining })) },
]);
const burnup = computed(() => [
  { name: "Scope", cls: "scope", points: series.value.map((p) => ({ time: p.time, value: p.scope })) },
  { name: "Done", cls: "done", points: series.value.map((p) => ({ time: p.time, value: p.done })) },
]);

// The cumulative flow chart counts tickets or points, as chosen.
const flowBy = ref<"tickets" | "points">("tickets");
const flow = computed(() =>
  history.value && range.value ? cumulativeFlow(b.value, history.value, sprint.value, range.value) : []);
// flowLines are the bands, bottom first, each the running total of the
// statuses up to it. A status keeps its colour by its place in the
// configured statuses.
const flowLines = computed(() => {
  let below = flow.value.map(() => 0);
  return flowStatuses(b.value, flow.value).map((st) => {
    const i = b.value.statuses.indexOf(st);
    below = flow.value.map((f, j) => below[j]! + (f.statuses[st]?.[flowBy.value] ?? 0));
    return {
      name: st || "(no status)",
      cls: "band " + (isDone(b.value, st) ? "done" : i < 0 ? "other" : "b" + (i % 4)),
      points: flow.value.map((f, j) => ({ time: f.time, value: Math.round(below[j]! * 100) / 100 })),
    };
  });
});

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
  <div v-else-if="range" class="charts">
    <section>
      <h2>Burndown</h2>
      <p class="muted">Points not done yet, out of the points in the sprint. Tickets without points count as 0.</p>
      <StepChart :label="'Burndown of ' + sprintLabel(sprint)" :range="range" :lines="burndown" />
    </section>
    <section>
      <h2>Burn-up</h2>
      <p class="muted">Points in the sprint, and points done.</p>
      <StepChart :label="'Burn-up of ' + sprintLabel(sprint)" :range="range" :lines="burnup" />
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
      <StepChart :label="'Cumulative flow of ' + sprintLabel(sprint)" :range="range" :lines="flowLines" areas />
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
