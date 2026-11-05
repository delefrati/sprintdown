<script setup lang="ts">
import { computed } from "vue";
import { RouterLink } from "vue-router";
import { loadedBoard, ticketIndex } from "../store";
import type { Ticket } from "../types";
import { isDone, ownerText, ticketPath, waitingOn } from "../tickets";

const { ticket } = defineProps<{ ticket: Ticket }>();

const unknownStatus = computed(() => ticket.status !== "" && !loadedBoard.value.statuses.includes(ticket.status));
const waiting = computed(() =>
  isDone(loadedBoard.value, ticket.status) ? [] : waitingOn(loadedBoard.value, ticket, ticketIndex.value));
</script>

<template>
  <RouterLink class="card" :to="ticketPath(ticket.id)">
    <div class="card-id">{{ ticket.id || ticket.path }}{{ unknownStatus ? " · " + ticket.status : "" }}</div>
    <div class="card-title">{{ ticket.title || "(no title)" }}</div>
    <div class="card-meta">
      <span v-if="ticket.owner">{{ ownerText(ticket.owner) }}</span>
      <span v-if="ticket.points != null" class="pill">{{ ticket.points }} pts</span>
      <span v-if="ticket.epic" class="pill epic">{{ ticket.epic }}</span>
      <span v-if="waiting.length" class="pill wait">waits on {{ waiting.join(", ") }}</span>
    </div>
  </RouterLink>
</template>
