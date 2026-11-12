<script setup lang="ts">
// ReportActions are the modules' buttons on a report, next to "Print or save
// as PDF", for the modules that are on. A button runs its module's action for
// the report, and error says if it failed, for the report to show. They don't
// print, as the report's other controls don't.
import { reportActions, type Report, type ReportAction } from "../moduleHost";

const { report } = defineProps<{ report: Report }>();
const error = defineModel<string>("error", { default: "" });

async function run(a: ReportAction) {
  error.value = "";
  try {
    await a.run(report);
  } catch (err) {
    error.value = `${a.label} failed: ${(err as Error).message}`;
  }
}
</script>

<template>
  <span v-if="reportActions.length" class="module-actions">
    <button v-for="a in reportActions" :key="a.module + a.label" type="button" @click="run(a)">{{ a.label }}</button>
  </span>
</template>
