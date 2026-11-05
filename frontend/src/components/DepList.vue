<script setup lang="ts">
import { computed } from "vue";
import { RouterLink } from "vue-router";
import { ticketIndex } from "../store";
import { ticketPath } from "../tickets";
import StatusTag from "./StatusTag.vue";

const props = defineProps<{ ids: string[] }>();

const deps = computed(() => props.ids.map((id) => ({ id, ticket: ticketIndex.value.get(id) })));
</script>

<template>
  <ul v-if="deps.length" class="deps">
    <li v-for="(d, i) in deps" :key="i">
      <RouterLink :to="ticketPath(d.id)">{{ d.id }}</RouterLink>
      <template v-if="d.ticket">{{ " " + d.ticket.title + " " }}<StatusTag :status="d.ticket.status" /></template>
      <span v-else class="pill wait">doesn't exist</span>
    </li>
  </ul>
  <template v-else>—</template>
</template>
