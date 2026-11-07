<script setup lang="ts">
// FieldEditor shows a ticket's field, its slot, with an Edit button, and
// edits it in place: Save or Enter saves it, Cancel or Escape puts it back. The
// owner's box suggests handles, and says when one is new.
import { computed, nextTick, ref, shallowRef } from "vue";
import { inputText, saveInput, type EditField } from "../edits";
import type { Notice } from "../moves";
import { collaborators, loadCollaborators, loadedBoard, serverIndex } from "../store";
import { ownerSuggestions } from "../tickets";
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
const suggestions = computed(() =>
  isOwner.value ? ownerSuggestions(loadedBoard.value.tickets, loadedBoard.value.people, collaborators.value ?? []) : []);
// isNew says the handle typed is in none of them. It waits for the collaborators,
// so it doesn't call one of them new. Owners are free text, so it can still be saved.
const isNew = computed(() => {
  const typed = text.value.trim();
  return isOwner.value && collaborators.value !== null && typed !== "" && !suggestions.value.includes(typed);
});

async function start() {
  if (isOwner.value) void loadCollaborators();
  text.value = inputText(server(), props.field);
  notice.value = null;
  editing.value = true;
  await nextTick();
  box.value?.focus();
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
      <input ref="box" v-model="text" :aria-label="field" :disabled="busy" :list="isOwner ? 'owner-suggestions' : undefined">
      <datalist v-if="isOwner" id="owner-suggestions">
        <option v-for="h in suggestions" :key="h" :value="h"></option>
      </datalist>
      <button type="submit" :disabled="busy">{{ busy ? "Saving…" : "Save" }}</button>
      <button type="button" :disabled="busy" @click="cancel">Cancel</button>
    </form>
    <template v-else>
      <div class="value"><slot /></div>
      <button v-if="!locked" ref="editButton" type="button" class="edit" :aria-label="'Edit ' + field" @click="start">Edit</button>
      <span v-else class="edit-locked muted" :title="locked" tabindex="0">can't edit</span>
    </template>
    <p v-if="editing && isNew" class="field-hint muted">New owner: no ticket, people list or collaborator has this handle.</p>
    <p v-if="notice" :class="['banner', 'field-notice', notice.kind]">{{ notice.text }}</p>
  </div>
</template>
