<script setup lang="ts">
// SprintToolbar picks the sprint a page shows, and shows its dates and goal.
// A page adds to the sprint's line in the info slot, and to the toolbar in
// the default one.
import type { Sprint } from "../types";

defineProps<{ options: [string, string][]; sp: Sprint | undefined }>();
const sprint = defineModel<string>({ required: true });
</script>

<template>
  <div class="toolbar">
    <select v-if="options.length" v-model="sprint" aria-label="Sprint">
      <option v-for="[v, label] in options" :key="v" :value="v">{{ label }}</option>
    </select>
    <div class="sprint-info">
      <span v-if="sp">{{ sp.start }} → {{ sp.end }}</span>
      <span v-if="sp?.goal" class="goal">{{ sp.goal }}</span>
      <slot name="info" />
    </div>
    <slot />
  </div>
</template>
