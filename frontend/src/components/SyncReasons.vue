<script setup lang="ts">
// SyncReasons says on the board why the Settings page's switches aren't working,
// since the board is where the user will be looking.
import { computed } from "vue";
import { board } from "../store";
import { pullWhy, pushWhy } from "../tickets";

const reasons = computed(() => [pullWhy(board.value?.local), pushWhy(board.value?.local)].filter(Boolean));
</script>

<template>
  <div v-if="reasons.length" class="sync-reasons">
    <span v-for="r in reasons" :key="r" class="muted">{{ r }}</span>
  </div>
</template>
