<script setup lang="ts">
// TicketLinks is links to tickets, separated by commas. An ID can be there
// twice, when two files share it, so they're keyed by place.
import { RouterLink } from "vue-router";
import { ticketPath } from "../tickets";

defineProps<{ ids: string[] }>();
</script>

<template>
  <template v-for="(id, i) in ids" :key="i">{{ i ? ", " : "" }}<RouterLink :to="ticketPath(id)">{{ id }}</RouterLink></template>
</template>
