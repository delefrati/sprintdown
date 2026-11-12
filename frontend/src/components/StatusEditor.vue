<script setup lang="ts">
// StatusEditor changes a ticket's status on its page. It's how a ticket gets
// cancelled, since a cancelled status has no column to drag it to, and how it
// comes back.
import { computed, ref, shallowRef, watch } from "vue";
import { editTicket } from "../edits";
import type { Notice } from "../moves";
import { loadedBoard as b, serverIndex } from "../store";
import { isCancelled } from "../tickets";
import type { Ticket } from "../types";
import StatusTag from "./StatusTag.vue";

const props = defineProps<{
  ticket: Ticket;
  locked?: string; // why it can't be edited now, if it can't
}>();

const busy = ref(false);
const notice = shallowRef<Notice | null>(null);

// server is the ticket as the server last sent it, which an edit changes.
const server = () => serverIndex.value.get(props.ticket.id) ?? props.ticket;

const chosen = ref(props.ticket.status);
watch(() => props.ticket.status, (status) => { chosen.value = status; });

// The board's columns and the cancelled statuses, and the ticket's own when
// it's neither, so it shows.
const options = computed(() =>
  [...new Set([...b.value.statuses, ...b.value.cancelled_statuses, props.ticket.status])].filter(Boolean));

async function save() {
  busy.value = true;
  try {
    notice.value = await editTicket(server(), "status", chosen.value);
  } finally {
    busy.value = false;
  }
  chosen.value = server().status; // what was saved, or what it stays as
}
</script>

<template>
  <div class="field-editor">
    <span v-if="locked" :title="locked"><StatusTag :status="ticket.status" /> <span class="edit-locked muted" tabindex="0">can't edit</span></span>
    <template v-else>
      <select v-model="chosen" aria-label="Status" :disabled="busy" @change="save">
        <option v-for="s in options" :key="s" :value="s">{{ s }}</option>
      </select>
      <StatusTag class="print-only" :status="ticket.status" />
    </template>
    <span v-if="isCancelled(b, ticket.status)" class="muted"> Not on the board, in the charts or in the reports.</span>
    <p v-if="notice" :class="['banner', 'field-notice', notice.kind]">{{ notice.text }}</p>
  </div>
</template>
