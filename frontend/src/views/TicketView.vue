<script setup lang="ts">
import { computed, shallowRef, watch, watchEffect } from "vue";
import { RouterLink, useRoute } from "vue-router";
import Avatar from "../components/Avatar.vue";
import BodyEditor from "../components/BodyEditor.vue";
import DepList from "../components/DepList.vue";
import FieldEditor from "../components/FieldEditor.vue";
import StatusEditor from "../components/StatusEditor.vue";
import { api } from "../api";
import type { EditField } from "../edits";
import { notices, whyHeld } from "../moves";
import { board, loadedBoard as b, serverIndex, sortedTickets } from "../store";
import type { TicketPage } from "../types";
import { fieldValue, isCancelled, localText, ownerText, sprintLabel, sprintPath, timeAgo } from "../tickets";

const route = useRoute();
const id = String(route.params.id); // App keys views by path, so a new ID is a new view
// notice is what the page says about the ticket's last change made here, such
// as a new ticket's ID that was taken (see NewTicketView).
const notice = computed(() => notices.get(id));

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
  return tk ? sortedTickets.value.filter((x) => x.depends_on.includes(tk.id) && !isCancelled(b.value, x.status)).map((x) => x.id) : [];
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

// fields are the rows below the title, after Status, which has its own editor.
// The ones with a field can be edited here.
const fields = computed((): { label: string; text: string; field?: EditField }[] => {
  const tk = t.value;
  if (!tk) return [];
  return [
    { label: "Sprint", text: sprintLabel(tk.sprint) },
    { label: "Owner", text: fieldValue(ownerText(tk.owner)), field: "owner" },
    { label: "Points", text: fieldValue(tk.points), field: "points" },
    { label: "Epic", text: fieldValue(tk.epic), field: "epic" },
    ...(tk.rank != null ? [{ label: "Rank", text: fieldValue(tk.rank) }] : []),
    ...Object.entries(tk.extra).map(([k, v]) => ({ label: k, text: fieldValue(v) })),
  ];
});

// locked says why the ticket can't be edited here, when it can't.
const locked = computed(() => (t.value?.local ? "Can't edit it here: " + whyHeld(t.value, "edit") : undefined));
</script>

<template>
  <template v-if="error">
    <p>Couldn't load {{ id }}: {{ error }}</p>
    <p><RouterLink to="/backlog?sprint=all">Back to the backlog</RouterLink></p>
  </template>
  <p v-else-if="!t" class="muted">Loading {{ id }}…</p>
  <article v-else class="ticket">
    <p class="crumbs"><RouterLink :to="sprintPath(t.sprint)">{{ sprintLabel(t.sprint) }}</RouterLink> / {{ t.id }}</p>
    <FieldEditor class="title" :ticket="t" field="title" :locked="locked">
      <h1>{{ t.title || "(no title)" }}</h1>
    </FieldEditor>
    <ul v-if="notice" class="notices">
      <li :class="['banner', notice.kind]">
        <span>{{ notice.text }}</span>
        <button type="button" :aria-label="'Dismiss the message about ' + id" @click="notices.delete(id)">×</button>
      </li>
    </ul>
    <div v-if="local" class="banner warn local">
      Not pushed: {{ local }}. This is the ticket as your clone has it. Its history is what's pushed.
    </div>
    <div v-if="problems.length" class="banner warn">
      <ul>
        <li v-for="(p, i) in problems" :key="i">{{ p.msg }}<span v-if="p.local" class="pill wait">not pushed</span></li>
      </ul>
    </div>
    <dl class="fields">
      <dt>Status</dt>
      <dd><StatusEditor :ticket="t" :locked="locked" /></dd>
      <template v-for="f in fields" :key="f.label">
        <dt>{{ f.label }}</dt>
        <dd>
          <FieldEditor v-if="f.field" :ticket="t" :field="f.field" :locked="locked">
            <span v-if="f.field === 'owner' && t.owner" class="who"><Avatar :owner="t.owner" /> {{ f.text }}</span>
            <template v-else>{{ f.text }}</template>
          </FieldEditor>
          <template v-else>{{ f.text }}</template>
        </dd>
      </template>
      <dt>File</dt>
      <dd><code>{{ t.path }}</code></dd>
    </dl>
    <h2>Depends on</h2>
    <FieldEditor :ticket="t" field="depends_on" :locked="locked">
      <DepList :ids="t.depends_on" />
    </FieldEditor>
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
    <BodyEditor :ticket="t" :locked="locked">
      <!-- Rendered by the server from markdown, with raw HTML left out. -->
      <div class="markdown" v-html="t.body_html"></div>
    </BodyEditor>
  </article>
</template>
