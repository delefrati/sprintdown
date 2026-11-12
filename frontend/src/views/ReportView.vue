<script setup lang="ts">
// ReportView is one sprint's report: what it committed to and completed, how
// its scope changed, what it didn't finish, and points completed per owner.
import { computed, shallowRef } from "vue";
import { RouterLink } from "vue-router";
import PrintButton from "../components/PrintButton.vue";
import ReportActions from "../components/ReportActions.vue";
import SprintToolbar from "../components/SprintToolbar.vue";
import StatusTag from "../components/StatusTag.vue";
import { sprintReport, type ReportTicket } from "../reports";
import { useSprintHistory } from "../sprintPage";
import { loadedBoard as b, names } from "../store";
import { formatTime, ownerName, ownerText, points, reportPath, sprintLabel, ticketCount, ticketPath } from "../tickets";

const { history, sprint, sp, range, options, blocker } = useSprintHistory(reportPath);

const report = computed(() =>
  history.value && range.value ? sprintReport(b.value, history.value, sprint.value, range.value) : null);

// A finished sprint links to the ones before and after it in the sprints
// file.
const neighbours = computed(() => {
  if (sp.value?.state !== "closed") return null;
  const i = b.value.sprints.indexOf(sp.value);
  const at = (j: number) => b.value.sprints[j] ? String(b.value.sprints[j]!.number) : null;
  return { previous: at(i - 1), next: at(i + 1) };
});

const total = (ts: ReportTicket[]) => `${ticketCount(ts.length)}, ${points(ts)} points`;
// printTitle heads the printed report, in place of the toolbar's sprint picker.
const printTitle = computed(() => `${sprintLabel(sprint.value)} report`);
// actionError says when a module's button failed.
const actionError = shallowRef("");
const place = (v: string | null | undefined) => (v == null ? "deleted" : v === "" ? "no sprint" : sprintLabel(v));
</script>

<template>
  <h1 class="print-only">{{ printTitle }}</h1>
  <SprintToolbar v-model="sprint" :options="options" :sp="sp">
    <div v-if="neighbours || report" class="toolbar-end">
      <div v-if="neighbours" class="pager">
        <RouterLink v-if="neighbours.previous" :to="reportPath(neighbours.previous)">← {{ sprintLabel(neighbours.previous) }}</RouterLink>
        <RouterLink v-if="neighbours.next" :to="reportPath(neighbours.next)">{{ sprintLabel(neighbours.next) }} →</RouterLink>
      </div>
      <ReportActions v-if="report && sp" v-model:error="actionError" :report="{ kind: 'sprint', sprint: String(sp.number) }" />
      <PrintButton v-if="report" />
    </div>
  </SprintToolbar>
  <p v-if="actionError" class="banner error">{{ actionError }}</p>
  <p v-if="blocker" :class="{ muted: blocker.muted }">{{ blocker.text }}</p>
  <div v-else-if="report" class="report">
    <section>
      <h2>Committed and completed</h2>
      <dl class="fields">
        <dt>Committed</dt>
        <dd>{{ total(report.committed) }}, in the sprint at its start</dd>
        <dt>Completed of those</dt>
        <dd>{{ total(report.committedDone) }}</dd>
        <dt>Completed in all</dt>
        <dd>{{ total(report.completed) }}, with the ones added during the sprint</dd>
      </dl>
    </section>

    <section>
      <h2>Scope changes</h2>
      <table v-if="report.changes.length" class="tickets">
        <thead><tr><th>When</th><th>Change</th><th>Ticket</th><th>Points</th><th>By</th></tr></thead>
        <tbody>
          <tr v-for="c in report.changes" :key="c.time + c.ticket.path + c.kind" :class="c.kind">
            <td><time :datetime="new Date(c.time).toISOString()">{{ formatTime(c.time) }}</time></td>
            <td>{{ c.kind === "added" ? "Added" : c.cancelled ? "Cancelled" : "Taken out, to " + place(c.to) }}</td>
            <td><RouterLink :to="ticketPath(c.ticket.id)">{{ c.ticket.id }}</RouterLink> {{ c.ticket.title }}</td>
            <td class="num">{{ c.ticket.points }}</td>
            <td>{{ c.author }}</td>
          </tr>
        </tbody>
      </table>
      <p v-else class="muted">No tickets were added or taken out after the start.</p>
    </section>

    <section>
      <h2>Not finished</h2>
      <table v-if="report.unfinished.length" class="tickets">
        <thead><tr><th>Ticket</th><th>Status at the end</th><th>Points</th><th>Now in</th></tr></thead>
        <tbody>
          <tr v-for="u in report.unfinished" :key="u.ticket.path">
            <td><RouterLink :to="ticketPath(u.ticket.id)">{{ u.ticket.id }}</RouterLink> {{ u.ticket.title }}</td>
            <td><StatusTag :status="u.status" /></td>
            <td class="num">{{ u.ticket.points }}</td>
            <td>{{ place(u.now) }}</td>
          </tr>
        </tbody>
      </table>
      <p v-else class="muted">Every ticket in the sprint at its end was done.</p>
    </section>

    <section>
      <h2>By owner</h2>
      <table v-if="report.byOwner.length" class="tickets">
        <thead><tr><th>Owner</th><th>Points completed</th><th>Tickets</th></tr></thead>
        <tbody>
          <tr v-for="o in report.byOwner" :key="o.owner">
            <td v-if="ownerName(o.owner, names)" :title="ownerText(o.owner)">{{ ownerName(o.owner, names) }}</td>
            <td v-else>{{ o.owner ? ownerText(o.owner) : "Unassigned" }}</td>
            <td class="num">{{ o.points }}</td>
            <td class="num">{{ o.tickets }}</td>
          </tr>
        </tbody>
      </table>
      <p v-else class="muted">Nothing was completed.</p>
    </section>
  </div>
</template>
