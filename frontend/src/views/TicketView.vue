<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch, watchEffect } from "vue";
import { RouterLink, useRoute, useRouter } from "vue-router";
import Attachments from "../components/Attachments.vue";
import Avatar from "../components/Avatar.vue";
import BodyEditor from "../components/BodyEditor.vue";
import DepList from "../components/DepList.vue";
import EpicColor from "../components/EpicColor.vue";
import EpicPill from "../components/EpicPill.vue";
import FieldEditor from "../components/FieldEditor.vue";
import MarkdownBody from "../components/MarkdownBody.vue";
import PrintButton from "../components/PrintButton.vue";
import StatusEditor from "../components/StatusEditor.vue";
import { api } from "../api";
import { ticketActions, type TicketAction } from "../moduleHost";
import type { EditField } from "../edits";
import { notices, whyHeld } from "../moves";
import { findPart, keepInView, partName, partPath, showPart } from "../parts";
import { board, loadedBoard as b, names, serverIndex, sortedTickets } from "../store";
import type { TicketPage } from "../types";
import { epicPath, fieldValue, isCancelled, isEpic, localText, ownerText, sprintLabel, sprintPath, ticketPath, timeAgo } from "../tickets";

const route = useRoute();
const router = useRouter();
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

// A module's button runs its action, and the page says if it failed.
const actionError = shallowRef("");
async function runAction(a: TicketAction, ticket: TicketPage) {
  actionError.value = "";
  try {
    await a.run(ticket);
  } catch (err) {
    actionError.value = `${a.label} failed: ${(err as Error).message}`;
  }
}

// A link to a part of the body, #/ticket/SPD-24#decision, opens the ticket
// there once the body has rendered and its tab is open: a reload, the back
// button and a new tab too. One to a part that isn't there now, because its
// heading was renamed or its comment removed, opens the ticket at the top, and
// the page says so. The part is shown when the link changes, not each time the
// body renders again, such as after a poll or an edit. One opened with the
// History tab open is shown when the Body tab is next opened.
const missingPart = shallowRef("");
let body: HTMLElement | null = null;
let partDue = true; // the link's part is still to be shown
let stopKeeping = () => {}; // stops keeping the part shown in view (see keepInView)
function goToPart() {
  stopKeeping();
  stopKeeping = () => {};
  const name = partName(route.hash);
  missingPart.value = "";
  if (!name || !body) return;
  const part = findPart(body, name);
  if (part) {
    showPart(part);
    stopKeeping = keepInView(part, body);
  } else {
    missingPart.value = name;
    window.scrollTo?.(0, 0);
  }
}
// showDuePart shows the link's part, when it's still to be shown and can be:
// the body has rendered, and isn't hidden by the History tab.
function showDuePart() {
  if (!partDue || !body || tab.value !== "body") return;
  partDue = false;
  goToPart();
}
function bodyRendered(el: HTMLElement | null) {
  body = el;
  // A poll can bring back the part the notice says is gone: the notice goes,
  // with no scroll, since the link didn't change.
  if (el && missingPart.value && findPart(el, missingPart.value)) missingPart.value = "";
  showDuePart();
}
// The part is shown on the next tick, once the whole update is done, so a link
// that also opens the Body tab finds the body shown and can scroll it: v-show
// shows it after even a post-flush watcher has run.
watch([() => route.hash, () => route.query.tab], ([hash], [oldHash]) => {
  if (hash !== oldHash) {
    partDue = true;
    missingPart.value = "";
  }
  void nextTick(showDuePart);
});
onBeforeUnmount(() => stopKeeping());
// A click on a part's mark puts its link in the address bar, and scrolls there
// again when it's already there.
function openPart(name: string) {
  if (partName(route.hash) === name) goToPart();
  else router.push(partPath(id, name));
}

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
    { label: "Owner", text: fieldValue(ownerText(tk.owner, names.value)), field: "owner" },
    { label: "Points", text: fieldValue(tk.points), field: "points" },
    { label: "Epic", text: fieldValue(tk.epic), field: "epic" },
    ...(tk.rank != null ? [{ label: "Rank", text: fieldValue(tk.rank) }] : []),
    // An epic's color has its own row, with its input.
    ...Object.entries(tk.extra).filter(([k]) => !(k === "color" && isEpic(tk))).map(([k, v]) => ({ label: k, text: fieldValue(v) })),
  ];
});

// locked says why the ticket can't be edited here, when it can't.
const locked = computed(() => (t.value?.local ? "Can't edit it here: " + whyHeld(t.value, "edit") : undefined));

// tabs are the sections below the fields, one showing at a time. The tab is in
// the URL, so a reload or a shared link keeps it, and it leaves no entry in the
// browser's history, as the charts' choices don't. Both stay in the page while
// hidden, so going to another tab doesn't lose a body being edited.
type Tab = "body" | "history";
const tabs = computed((): { name: Tab; label: string }[] => [
  { name: "body", label: "Body" },
  { name: "history", label: history.value.length ? `History (${history.value.length})` : "History" },
]);
const tab = computed((): Tab => (route.query.tab === "history" ? "history" : "body"));
// The link's part stays in the address, so a reload still leads to it.
function pick(name: Tab) {
  router.replace({ query: { ...route.query, tab: name === "body" ? undefined : name }, hash: route.hash });
}
// The arrow keys, Home and End go from tab to tab, and only the open tab is in
// the page's Tab order, as is usual for tabs.
const tabButtons = ref<HTMLElement[]>([]);
function tabKey(e: KeyboardEvent, i: number) {
  const last = tabs.value.length - 1;
  const to = ({ ArrowRight: i === last ? 0 : i + 1, ArrowLeft: i === 0 ? last : i - 1, Home: 0, End: last } as Record<string, number>)[e.key];
  if (to === undefined) return;
  e.preventDefault();
  pick(tabs.value[to]!.name);
  tabButtons.value[to]?.focus();
}
</script>

<template>
  <template v-if="error">
    <p>Couldn't load {{ id }}: {{ error }}</p>
    <p><RouterLink to="/list?scope=all">Back to the list</RouterLink></p>
  </template>
  <p v-else-if="!t" class="muted">Loading {{ id }}…</p>
  <template v-else>
    <!-- Outside the article, so the button is at the page's right, as on the reports. -->
    <div class="ticket-top">
      <p class="crumbs"><RouterLink :to="sprintPath(t.sprint)">{{ sprintLabel(t.sprint) }}</RouterLink> / {{ t.id }}</p>
      <PrintButton />
    </div>
    <article class="ticket">
      <p v-if="ticketActions.length" class="module-actions">
        <button v-for="a in ticketActions" :key="a.module + a.label" type="button" @click="runAction(a, t)">{{ a.label }}</button>
      </p>
      <p v-if="actionError" class="banner error">{{ actionError }}</p>
      <FieldEditor class="title" :ticket="t" field="title" :locked="locked">
        <h1>{{ t.title || "(no title)" }}</h1>
      </FieldEditor>
      <ul v-if="notice || missingPart" class="notices">
        <li v-if="notice" :class="['banner', notice.kind]">
          <span>{{ notice.text }}<template v-if="notice.link">{{ " " }}<RouterLink :to="ticketPath(notice.link)">{{ notice.link }}</RouterLink></template></span>
          <button type="button" :aria-label="'Dismiss the message about ' + id" @click="notices.delete(id)">×</button>
        </li>
        <li v-if="missingPart" class="banner warn missing-part">
          <span>The link leads to #{{ missingPart }}, which isn't in this ticket now: its heading may have been renamed, or its comment removed.</span>
          <button type="button" aria-label="Dismiss the message about the link" @click="missingPart = ''">×</button>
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
              <EpicPill v-else-if="f.field === 'epic' && t.epic" :label="t.epic" />
              <template v-else>{{ f.text }}</template>
            </FieldEditor>
            <template v-else>{{ f.text }}</template>
          </dd>
        </template>
        <dt>Depends on</dt>
        <dd>
          <FieldEditor :ticket="t" field="depends_on" :locked="locked">
            <DepList :ids="t.depends_on" />
          </FieldEditor>
        </dd>
        <dt>Blocks</dt>
        <dd><DepList :ids="blocks" /></dd>
        <template v-if="isEpic(t)">
          <dt>Color</dt>
          <dd><EpicColor :ticket="t" :locked="locked" /></dd>
          <dt>Epic report</dt>
          <dd><RouterLink class="epic-report" :to="epicPath(t.title)">{{ t.title }}</RouterLink></dd>
        </template>
        <dt>File</dt>
        <dd><code>{{ t.path }}</code></dd>
      </dl>
      <div class="ticket-tabs" role="tablist" aria-label="Sections of the ticket">
        <button v-for="(s, i) in tabs" :id="'ticket-tab-' + s.name" :key="s.name" ref="tabButtons" type="button" role="tab"
          :class="{ on: tab === s.name }" :aria-selected="tab === s.name" :aria-controls="'ticket-panel-' + s.name"
          :tabindex="tab === s.name ? 0 : -1" @click="pick(s.name)" @keydown="tabKey($event, i)">
          {{ s.label }}
        </button>
      </div>
      <div v-show="tab === 'body'" id="ticket-panel-body" role="tabpanel" aria-labelledby="ticket-tab-body">
        <BodyEditor :ticket="t" :locked="locked">
          <MarkdownBody :html="t.body_html" :page="ticketPath(t.id)" @open-part="openPart" @rendered="bodyRendered" />
        </BodyEditor>
        <Attachments :files="t.attachments ?? []" />
      </div>
      <div v-show="tab === 'history'" id="ticket-panel-history" role="tabpanel" aria-labelledby="ticket-tab-history" tabindex="0">
        <p v-if="t.history_error" class="muted">No history: {{ t.history_error }}</p>
        <ul v-else-if="history.length" class="history">
          <li v-for="e in history" :key="e.commit">
            <span class="what">{{ e.what }}</span>
            <span class="muted">{{ " by " + e.author + ", " }}<time :datetime="e.time" :title="e.when">{{ e.ago }}</time></span>
          </li>
        </ul>
        <p v-else class="muted">Not committed yet.</p>
      </div>
    </article>
  </template>
</template>
