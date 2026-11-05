<script setup lang="ts">
// FieldEditor shows a ticket's field, its slot, with an Edit button, and
// edits it in place: Save or Enter saves it, Cancel or Escape puts it back.
import { nextTick, ref, shallowRef } from "vue";
import { inputText, saveInput, type EditField } from "../edits";
import type { Notice } from "../moves";
import { serverIndex } from "../store";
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

// server is the ticket as the server last sent it, which an edit changes. An
// answer updates it at once, before the page fetches the ticket again, so an
// edit right after another starts from the value just saved.
const server = () => serverIndex.value.get(props.ticket.id) ?? props.ticket;

async function start() {
  text.value = inputText(server(), props.field);
  notice.value = null;
  editing.value = true;
  await nextTick();
  box.value?.focus();
}

function cancel() {
  if (!busy.value) editing.value = false;
}

async function submit() {
  busy.value = true;
  try {
    notice.value = await saveInput(server(), props.field, text.value);
  } finally {
    busy.value = false;
  }
  // A change saved but not pushed yet is still saved.
  if (!notice.value || notice.value.kind === "warn") editing.value = false;
}
</script>

<template>
  <div class="field-editor">
    <form v-if="editing" class="field-edit" @submit.prevent="submit" @keydown.esc.prevent="cancel">
      <input ref="box" v-model="text" :aria-label="field" :disabled="busy">
      <button type="submit" :disabled="busy">{{ busy ? "Saving…" : "Save" }}</button>
      <button type="button" :disabled="busy" @click="cancel">Cancel</button>
    </form>
    <template v-else>
      <div class="value"><slot /></div>
      <button v-if="!locked" type="button" class="edit" :aria-label="'Edit ' + field" @click="start">Edit</button>
      <span v-else class="edit-locked muted" :title="locked">can't edit</span>
    </template>
    <p v-if="notice" :class="['banner', 'field-notice', notice.kind]">{{ notice.text }}</p>
  </div>
</template>
