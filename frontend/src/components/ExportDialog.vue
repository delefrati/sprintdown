<script setup lang="ts">
// ExportDialog is what comes before an export: what will be saved, whether to
// put the bodies in, and a Download button that saves it. Nothing is saved
// until then.
import { computed, onMounted, onUnmounted, ref } from "vue";
import { downloadCSV, ticketsTable } from "../csv";
import { ticketCount } from "../tickets";
import type { Ticket } from "../types";

const props = defineProps<{ tickets: Ticket[]; fileName: string }>();
const emit = defineEmits<{ done: [] }>();

const withBody = ref(false);
const columns = computed(() => ticketsTable(props.tickets, { body: withBody.value }).headers);

function download() {
  downloadCSV(props.fileName, ticketsTable(props.tickets, { body: withBody.value }));
  emit("done");
}

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape") emit("done");
}
const first = ref<HTMLButtonElement>();
onMounted(() => {
  document.addEventListener("keydown", onKey);
  first.value?.focus();
});
onUnmounted(() => document.removeEventListener("keydown", onKey));
</script>

<template>
  <div class="dialog-back">
    <div class="dialog export-dialog" role="dialog" aria-modal="true" aria-label="Export CSV">
      <h2>Export CSV</h2>
      <p>{{ ticketCount(tickets.length) }}, as the List shows them now, saved as <code>{{ fileName }}</code>.</p>
      <p class="muted">A column for each frontmatter field, so a spreadsheet opens it and <code>sprintdown import</code> reads it back:</p>
      <p class="export-columns">{{ columns.join(", ") }}</p>
      <label class="check">
        <input v-model="withBody" type="checkbox" name="with-body">
        Include each ticket's body, its markdown text, in a last column
      </label>
      <div class="dialog-buttons">
        <button ref="first" type="button" @click="download">Download</button>
        <button type="button" @click="emit('done')">Cancel</button>
      </div>
    </div>
  </div>
</template>
