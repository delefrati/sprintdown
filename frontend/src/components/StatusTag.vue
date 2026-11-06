<script setup lang="ts">
import { computed } from "vue";
import { loadedBoard } from "../store";
import { isCancelled, isDone } from "../tickets";

const props = defineProps<{ status: string }>();

// A computed, so a new board re-renders the tag only when this changes.
const done = computed(() => isDone(loadedBoard.value, props.status));
const cancelled = computed(() => isCancelled(loadedBoard.value, props.status));
</script>

<template>
  <span class="status" :class="{ done, cancelled }">{{ status }}</span>
</template>
