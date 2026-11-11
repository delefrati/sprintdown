<script setup lang="ts">
// The test-echo module's page: the last title the ticket page's "Echo the
// title" button asked the module for.
import { echoed } from "./echo";
</script>

<template>
  <div class="test-echo">
    <h1>Echo</h1>
    <p v-if="echoed" class="echoed">{{ echoed.id }} on {{ echoed.board }}: {{ echoed.title }}</p>
    <p v-else class="muted">Nothing echoed yet. Use "Echo the title" on a ticket's page.</p>
  </div>
</template>
