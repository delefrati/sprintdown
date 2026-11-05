<script setup lang="ts">
import { computed, shallowRef, watch, watchEffect } from "vue";
import { RouterLink, useRoute } from "vue-router";
import DepList from "../components/DepList.vue";
import StatusTag from "../components/StatusTag.vue";
import { api } from "../api";
import { board, loadedBoard as b, serverIndex, sortedTickets } from "../store";
import type { TicketPage } from "../types";
import { fieldValue, localText, ownerText, sprintLabel, sprintPath, timeAgo } from "../tickets";

const route = useRoute();
const id = String(route.params.id); // App keys views by path, so a new ID is a new view

const t = shallowRef<TicketPage | null>(null); // last /api/tickets response
const error = shallowRef("");
let seen: string | null = null; // this ticket's /api/board entry when t was fetched

// On each new board, fetch the ticket again only when its own /api/board entry
// changed. Other changes, such as a ticket that now depends on this one, are
// drawn from the board without a fetch. A newer board, or leaving the page,
// makes a fetch still in flight stale, so an older answer can't overwrite a
// newer one.
watch(board, async (_board, _old, onCleanup) => {
  let stale = false;
  onCleanup(() => { stale = true; });
  // The server's entry, not the one shown with a move in flight, which the
  // ticket page doesn't fetch.
  const entry = JSON.stringify(serverIndex.value.get(id) ?? null);
  if (t.value && entry === seen) return;
  try {
    const res = await api("/api/tickets/" + encodeURIComponent(id));
    const fresh = await res.json();
    if (!res.ok) throw new Error(fresh.error || res.statusText);
    if (stale) return;
    t.value = fresh;
    seen = entry;
    error.value = "";
  } catch (err) {
    if (!stale) error.value = (err as Error).message;
  }
}, { immediate: true });

// The tab shows the ticket, or just its ID while it hasn't loaded.
watchEffect(() => {
  document.title = (t.value && !error.value ? t.value.id + " " + t.value.title : id) + " · sprintdown";
});

const blocks = computed(() => {
  const tk = t.value;
  return tk ? sortedTickets.value.filter((x) => x.depends_on.includes(tk.id)).map((x) => x.id) : [];
});
// local says how the user's clone has the ticket, when that isn't pushed.
const local = computed(() => (t.value ? localText(t.value, b.value.local?.remote) : ""));
const problems = computed(() => b.value.problems.filter((p) => p.path === t.value?.path));

// history is the ticket's events, newest first, each with a line saying what
// changed.
const history = computed(() =>
  [...(t.value?.history ?? [])].reverse().map((e) => ({
    ...e,
    what: e.kind === "created" ? "Created" : e.kind === "deleted" ? "Deleted"
      : (e.changes ?? []).map((c) => `${c.field} ${fieldValue(c.from)} → ${fieldValue(c.to)}`).join(", "),
    ago: timeAgo(e.time),
    when: new Date(e.time).toLocaleString(),
  })));

// fields are the rows below the title, after Status, which is a tag.
const fields = computed((): [string, string][] => {
  const tk = t.value;
  if (!tk) return [];
  return [
    ["Sprint", sprintLabel(tk.sprint)],
    ["Owner", fieldValue(ownerText(tk.owner))],
    ["Points", fieldValue(tk.points)],
    ["Epic", fieldValue(tk.epic)],
    ...Object.entries(tk.extra).map(([k, v]): [string, string] => [k, fieldValue(v)]),
  ];
});
</script>

<template>
  <template v-if="error">
    <p>Couldn't load {{ id }}: {{ error }}</p>
    <p><RouterLink to="/backlog?sprint=all">Back to the backlog</RouterLink></p>
  </template>
  <p v-else-if="!t" class="muted">Loading {{ id }}…</p>
  <article v-else class="ticket">
    <p class="crumbs"><RouterLink :to="sprintPath(t.sprint)">{{ sprintLabel(t.sprint) }}</RouterLink> / {{ t.id }}</p>
    <h1>{{ t.title || "(no title)" }}</h1>
    <div v-if="local" class="banner warn local">
      Not pushed: {{ local }}. This is the ticket as your clone has it. Its history is what's pushed.
    </div>
    <div v-if="problems.length" class="banner warn">
      <ul><li v-for="(p, i) in problems" :key="i">{{ p.msg }}</li></ul>
    </div>
    <dl class="fields">
      <dt>Status</dt>
      <dd><StatusTag :status="t.status" /></dd>
      <template v-for="[k, v] in fields" :key="k">
        <dt>{{ k }}</dt>
        <dd>{{ v }}</dd>
      </template>
      <dt>File</dt>
      <dd><code>{{ t.path }}</code></dd>
    </dl>
    <h2>Depends on</h2>
    <DepList :ids="t.depends_on" />
    <h2>Blocks</h2>
    <DepList :ids="blocks" />
    <h2>History</h2>
    <p v-if="t.history_error" class="muted">No history: {{ t.history_error }}</p>
    <ul v-else-if="history.length" class="history">
      <li v-for="e in history" :key="e.commit">
        <span class="what">{{ e.what }}</span>
        <span class="muted">{{ " by " + e.author + ", " }}<time :datetime="e.time" :title="e.when">{{ e.ago }}</time></span>
      </li>
    </ul>
    <p v-else class="muted">Not committed yet.</p>
    <hr>
    <!-- Rendered by the server from markdown, with raw HTML left out. -->
    <div class="markdown" v-html="t.body_html"></div>
  </article>
</template>
