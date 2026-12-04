<script setup lang="ts">
// FieldEditor shows a ticket's field, its slot, with an Edit button, and
// edits it in place: Save or Enter saves it, Cancel or Escape puts it back. The
// owner's and the epic's boxes list every entry when they open, and filter them
// as the user types (see SuggestBox). The owner's lists handles, with the people
// setting's names as their labels, so typing part of a name finds its handle, and
// says when one is new; the epic's lists open epics and the labels with no epic
// ticket, and says when a label is new or its epic is closed.
import { computed, nextTick, ref, shallowRef } from "vue";
import SuggestBox from "./SuggestBox.vue";
import { inputText, saveInput, type EditField } from "../edits";
import type { Notice } from "../moves";
import { collaborators, loadCollaborators, loadedBoard, names, serverIndex } from "../store";
import { epicHint, epicSuggestions, isEpic as isEpicTicket, ownerName, ownerSuggestions, ticketCount } from "../tickets";
import type { Ticket } from "../types";

const props = defineProps<{
  ticket: Ticket;
  field: EditField;
  locked?: string; // why it can't be edited now, if it can't
}>();

const editing = ref(false);
const text = ref("");
const busy = ref(false);
const notice = shallowRef<Notice | null>(null);
const box = ref<HTMLInputElement | null>(null);
const suggest = ref<InstanceType<typeof SuggestBox> | null>(null);
const editButton = ref<HTMLButtonElement | null>(null);

// stop ends the edit, with the focus back on the Edit button, so the keyboard
// carries on from this field and not from the top of the page.
async function stop() {
  editing.value = false;
  await nextTick();
  editButton.value?.focus();
}

// server is the ticket as the server last sent it, which an edit changes. An
// answer updates it at once, before the page fetches the ticket again, so an
// edit right after another starts from the value just saved.
const server = () => serverIndex.value.get(props.ticket.id) ?? props.ticket;

const isOwner = computed(() => props.field === "owner");
const isEpic = computed(() => props.field === "epic");
const listID = computed(() => (isOwner.value ? "owner-suggestions" : isEpic.value ? "epic-suggestions" : undefined));
const suggestions = computed(() =>
  isOwner.value ? ownerSuggestions(loadedBoard.value.tickets, loadedBoard.value.people, collaborators.value ?? [])
    : isEpic.value ? epicSuggestions(loadedBoard.value) : []);
const entries = computed(() => suggestions.value.map((v) => ({ value: v, label: isOwner.value ? ownerName(v, names.value) || undefined : undefined })));
// isNew says the handle typed is in none of them. It waits for the collaborators,
// so it doesn't call one of them new. Owners are free text, so it can still be saved.
const isNew = computed(() => {
  const typed = text.value.trim();
  return isOwner.value && collaborators.value !== null && typed !== "" && !suggestions.value.includes(typed);
});
const hint = computed(() => {
  // An epic ticket's own epic field isn't work under a label, so it makes none.
  if (isEpic.value) return isEpicTicket(props.ticket) ? "" : epicHint(loadedBoard.value, text.value);
  // Saving a new title on an epic ticket takes every ticket with its label along.
  if (props.field === "title" && isEpicTicket(props.ticket)) {
    const title = server().title;
    const renamed = text.value.trim();
    if (!renamed || renamed === title) return "";
    return `Saving also changes the epic label on ${ticketCount(loadedBoard.value.tickets.filter((t) => t.epic === title).length)}.`;
  }
  return isNew.value ? "New owner: no ticket, people list or collaborator has this handle." : "";
});

async function start() {
  if (isOwner.value) void loadCollaborators();
  text.value = inputText(server(), props.field);
  notice.value = null;
  editing.value = true;
  await nextTick();
  if (suggest.value) suggest.value.focus();
  else box.value?.focus();
}

function cancel() {
  if (!busy.value) void stop();
}

async function submit() {
  busy.value = true;
  try {
    notice.value = await saveInput(server(), props.field, text.value);
  } finally {
    busy.value = false;
  }
  // A change saved but not pushed yet is still saved.
  if (!notice.value || notice.value.kind === "warn") void stop();
}
</script>

<template>
  <div class="field-editor">
    <form v-if="editing" class="field-edit" @submit.prevent="submit" @keydown.esc.prevent="cancel">
      <SuggestBox v-if="listID" :id="listID" ref="suggest" v-model="text" :label="field" :disabled="busy"
        :entries="entries" :current="inputText(server(), field)" />
      <input v-else ref="box" v-model="text" :aria-label="field" :disabled="busy">
      <button type="submit" :disabled="busy">{{ busy ? "Saving…" : "Save" }}</button>
      <button type="button" :disabled="busy" @click="cancel">Cancel</button>
    </form>
    <template v-else>
      <div class="value"><slot /></div>
      <button v-if="!locked" ref="editButton" type="button" class="edit" :aria-label="'Edit ' + field" @click="start">Edit</button>
      <span v-else class="edit-locked muted" :title="locked" tabindex="0">can't edit</span>
    </template>
    <p v-if="editing && hint" class="field-hint muted">{{ hint }}</p>
    <p v-if="notice" :class="['banner', 'field-notice', notice.kind]">{{ notice.text }}</p>
  </div>
</template>
