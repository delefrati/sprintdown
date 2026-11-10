<script setup lang="ts">
// The New ticket page: a form with the fields and an optional body. The server
// takes the next free ID, writes the file, checks, commits and pushes, as for
// a move (POST /api/tickets, see design.md). Once it's made, the ticket's page
// opens, with a notice when its first ID was taken or it isn't pushed yet.
// Above the form, the project's own rules for a new ticket, from INSTRUCTIONS.md
// in the tickets dir, when it has one; the fields in its required_fields
// setting are marked as required. Files pasted, dropped on the body or picked
// with Attach are committed with the ticket (see attach.ts).
import { computed, ref, toRef } from "vue";
import { useRoute, useRouter } from "vue-router";
import Attachments from "../components/Attachments.vue";
import { useAttach } from "../attach";
import { parseInput } from "../edits";
import { notices, sendChange } from "../moves";
import { loadedBoard as b } from "../store";
import { epicHint, epicSuggestions, sprintLabel, ticketPath } from "../tickets";

const route = useRoute();
const router = useRouter();

// sprints are the ones a ticket can go in: those not closed, and Backlog.
const sprints = computed(() => [
  ...b.value.sprints.filter((s) => s.state !== "closed").map((s): [string, string] => [String(s.number), sprintLabel(String(s.number))]),
  ["backlog", "Backlog"] as [string, string],
]);

// The sprint starts as the one in ?sprint=, as from a board, when it's one of
// those, or else the current one.
const asked = typeof route.query.sprint === "string" ? route.query.sprint : "";
const current = b.value.current_sprint != null ? String(b.value.current_sprint) : "backlog";
const startSprint = sprints.value.some(([v]) => v === asked) ? asked
  : sprints.value.some(([v]) => v === current) ? current : "backlog";

const form = ref({
  title: "", status: b.value.statuses[0] ?? "", sprint: startSprint,
  owner: "", points: "", epic: "", depends_on: "", body: "",
});
const busy = ref(false);
const error = ref("");

const area = ref<HTMLTextAreaElement | null>(null);
const picker = ref<HTMLInputElement | null>(null);
const attach = useAttach(toRef(form.value, "body"), area);
const { files: newFiles, listed, problem } = attach;

// The form's fields that required_fields lists, and the ones it lists that the
// form has no box for, which go in the file by hand.
const FORM_FIELDS = ["title", "status", "sprint", "owner", "points", "epic", "depends_on"];
const required = computed(() => new Set(b.value.required_fields ?? []));
const needs = (field: string) => required.value.has(field);
const notOnForm = computed(() => [...required.value].filter((f) => !FORM_FIELDS.includes(f)));

const epics = computed(() => epicSuggestions(b.value));
const epicNote = computed(() => epicHint(b.value, form.value.epic));

async function submit() {
  error.value = "";
  const f = form.value;
  let points, deps;
  try {
    points = parseInput("points", f.points);
    deps = parseInput("depends_on", f.depends_on);
  } catch (err) {
    error.value = (err as Error).message;
    return;
  }
  let files;
  try {
    files = await attach.sending();
  } catch (err) {
    error.value = `Couldn't create the ticket: ${(err as Error).message}.`;
    return;
  }
  busy.value = true;
  try {
    const { notice, answer } = await sendChange("/api/tickets", {
      title: f.title, status: f.status, sprint: f.sprint, owner: f.owner, points, epic: f.epic,
      depends_on: deps ?? [], body: f.body, ...(files.length ? { files } : {}),
    }, { failed: "Couldn't create the ticket", done: "Created the ticket" });
    const id = answer?.ticket?.id;
    // A ticket committed but not pushed yet is made: its page says so.
    if (!id || notice?.kind === "error") {
      error.value = notice?.text ?? "Couldn't create the ticket: the server's answer has no ticket.";
      return;
    }
    if (notice) notices.set(id, notice);
    else if (answer.id_taken) {
      // It keeps the new epic's link, if there is one.
      const made = notices.get(id);
      notices.set(id, { ...made, kind: "warn", text: `${answer.id_taken} was taken on the remote meanwhile, so this ticket is ${id}.` + (made ? " " + made.text : "") });
    }
    await router.push(ticketPath(id));
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <h1>New ticket</h1>
  <details v-if="b.instructions_html" class="ticket-rules">
    <summary>Rules for new tickets</summary>
    <div class="markdown" v-html="b.instructions_html"></div>
  </details>
  <form class="new-ticket" @submit.prevent="submit">
    <label>Title <input v-model="form.title" required :disabled="busy"></label>
    <label>Status
      <select v-model="form.status" :disabled="busy">
        <option v-for="s in b.statuses" :key="s" :value="s">{{ s }}</option>
      </select>
    </label>
    <label>Sprint
      <select v-model="form.sprint" :disabled="busy">
        <option v-for="[v, label] in sprints" :key="v" :value="v">{{ label }}</option>
      </select>
    </label>
    <label><span>Owner<span v-if="needs('owner')" class="required"> (required)</span></span>
      <input v-model="form.owner" :required="needs('owner')" :disabled="busy" placeholder="a handle, such as delefrati"></label>
    <label><span>Points<span v-if="needs('points')" class="required"> (required)</span></span>
      <input v-model="form.points" :required="needs('points')" :disabled="busy" inputmode="decimal"></label>
    <label><span>Epic<span v-if="needs('epic')" class="required"> (required)</span></span>
      <input v-model="form.epic" :required="needs('epic')" :disabled="busy" list="epic-suggestions"></label>
    <datalist id="epic-suggestions">
      <option v-for="e in epics" :key="e" :value="e"></option>
    </datalist>
    <p v-if="epicNote" class="field-hint muted">{{ epicNote }}</p>
    <label><span>Depends on<span v-if="needs('depends_on')" class="required"> (required)</span></span>
      <input v-model="form.depends_on" :required="needs('depends_on')" :disabled="busy" placeholder="SPD-1, SPD-2"></label>
    <p v-if="notOnForm.length" class="field-hint muted">
      This project needs {{ notOnForm.join(", ") }} on every ticket, and this form can't set
      {{ notOnForm.length === 1 ? "it" : "them" }}, so a ticket made here is stopped. Write its file by hand instead.
    </p>
    <label>Body <textarea ref="area" v-model="form.body" rows="8" :disabled="busy" placeholder="Markdown"
      @paste="attach.onPaste" @dragover="attach.onDragOver" @drop="attach.onDrop"></textarea></label>
    <div class="attach-row">
      <button type="button" class="attach" :disabled="busy" title="Attach files: or paste them, or drop them on the body"
        @click="picker?.click()">Attach…</button>
      <input ref="picker" type="file" multiple hidden aria-label="Attach files" @change="attach.onPick">
      <span class="muted">or paste files, or drop them on the body</span>
    </div>
    <p v-if="problem" class="banner error">{{ problem }}</p>
    <Attachments :files="listed" :local="newFiles" title="New files" />
    <p v-if="error" class="banner error">{{ error }}</p>
    <div><button type="submit" :disabled="busy || !form.title.trim()">{{ busy ? "Creating…" : "Create" }}</button></div>
  </form>
</template>
