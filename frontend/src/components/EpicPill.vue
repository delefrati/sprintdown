<script setup lang="ts">
// EpicPill is an epic's label in its color. The style is set by script, which the
// page's CSP allows, unlike a style attribute in the page's HTML.
import { computed } from "vue";
import { hashColor, textOn } from "../epicColor";
import { epicColorMap } from "../store";

const props = defineProps<{ label: string }>();
const color = computed(() => epicColorMap.value.get(props.label) ?? hashColor(props.label));
</script>

<template>
  <span class="pill epic" :style="{ background: color, color: textOn(color) }">{{ label }}</span>
</template>
