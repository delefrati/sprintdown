<script setup lang="ts">
// SprintToolbar picks the sprint a page shows, and shows its dates and goal.
// A page adds to the sprint's line in the info slot, and to the toolbar in
// the default one. Without sp, it picks something else, such as an epic,
// named by label.
import type { Sprint } from "../types";

const { label = "Sprint" } = defineProps<{ options: [string, string][]; sp?: Sprint; label?: string }>();
const sprint = defineModel<string>({ required: true });
</script>

<template>
  <div class="toolbar">
    <select v-if="options.length" v-model="sprint" :aria-label="label">
      <option v-for="[v, text] in options" :key="v" :value="v">{{ text }}</option>
    </select>
    <div class="sprint-info">
      <span v-if="sp">{{ sp.start }} → {{ sp.end }}</span>
      <span v-if="sp?.goal" class="goal">{{ sp.goal }}</span>
      <slot name="info" />
    </div>
    <slot />
  </div>
</template>
