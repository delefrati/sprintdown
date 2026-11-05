<script setup lang="ts">
import { computed } from "vue";
import { RouterLink } from "vue-router";
import { dragging } from "../moves";
import { loadedBoard, pending, ticketIndex } from "../store";
import type { Ticket } from "../types";
import { isDone, ownerText, ticketPath, waitingOn } from "../tickets";

const { ticket } = defineProps<{ ticket: Ticket }>();

const unknownStatus = computed(() => ticket.status !== "" && !loadedBoard.value.statuses.includes(ticket.status));
const waiting = computed(() =>
  isDone(loadedBoard.value, ticket.status) ? [] : waitingOn(loadedBoard.value, ticket, ticketIndex.value));

// A ticket with no ID can't move, and one with a move in flight can't move
// again until it's answered.
const moving = computed(() => pending.has(ticket.id));
const movable = computed(() => !!ticket.id && !moving.value);

// start runs only for a movable card: the others have draggable="false".
function start(e: DragEvent) {
  e.dataTransfer?.setData("text/plain", ticket.id); // Firefox won't start a drag without data
  if (e.dataTransfer) e.dataTransfer.effectAllowed = "move";
  dragging.value = ticket;
}
</script>

<template>
  <RouterLink class="card" :class="{ pending: moving }" :to="ticketPath(ticket.id)" :draggable="movable ? 'true' : 'false'"
    @dragstart="start" @dragend="dragging = null">
    <div class="card-id">{{ ticket.id || ticket.path }}{{ unknownStatus ? " · " + ticket.status : "" }}</div>
    <div class="card-title">{{ ticket.title || "(no title)" }}</div>
    <div class="card-meta">
      <span v-if="ticket.owner">{{ ownerText(ticket.owner) }}</span>
      <span v-if="ticket.points != null" class="pill">{{ ticket.points }} pts</span>
      <span v-if="ticket.epic" class="pill epic">{{ ticket.epic }}</span>
      <span v-if="waiting.length" class="pill wait">waits on {{ waiting.join(", ") }}</span>
      <span v-if="moving" class="pill moving">moving…</span>
    </div>
  </RouterLink>
</template>
