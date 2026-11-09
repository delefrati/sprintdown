<script setup lang="ts">
// EpicColor changes the color of an epic ticket: an edit of its color field, one
// line in the file. Clearing it goes back to the color from the title's hash.
import { computed, ref, shallowRef } from "vue";
import { hashColor, validColor } from "../epicColor";
import { postChange, type Notice } from "../moves";
import { serverIndex } from "../store";
import type { Ticket } from "../types";

const props = defineProps<{ ticket: Ticket; locked?: string }>();

// stored is the field as the server last sent it, which an edit changes.
const stored = computed(() => {
  const v = (serverIndex.value.get(props.ticket.id) ?? props.ticket).extra.color;
  return v === undefined ? null : v;
});
const shown = computed(() => (validColor(stored.value) ? stored.value.toLowerCase() : hashColor(props.ticket.title)));

const busy = ref(false);
const notice = shallowRef<Notice | null>(null);
async function save(to: string | null) {
  busy.value = true;
  try {
    notice.value = await postChange("/api/tickets/" + encodeURIComponent(props.ticket.id) + "/edit",
      { field: "color", from: stored.value, to }, { failed: "Couldn't save the color", done: "Saved the color" });
  } finally {
    busy.value = false;
  }
}
function picked(e: Event) {
  const to = (e.target as HTMLInputElement).value;
  if (to !== stored.value) void save(to);
}
</script>

<template>
  <div class="epic-color">
    <input type="color" aria-label="Epic color" :value="shown" :disabled="busy || !!locked" :title="locked" @change="picked">
    <button v-if="stored !== null" type="button" class="clear-color" :disabled="busy || !!locked" @click="save(null)">Clear</button>
    <span v-else class="muted">From the title</span>
    <p v-if="notice" :class="['banner', 'field-notice', notice.kind]">{{ notice.text }}</p>
  </div>
</template>
