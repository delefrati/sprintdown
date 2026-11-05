<script setup lang="ts">
// BarChart is one row per bar: its label, a bar as long as its value next to
// the biggest one, and the value as text. A bar's length is an SVG attribute,
// so nothing sets a style attribute.
import { computed } from "vue";
import { RouterLink } from "vue-router";

const props = defineProps<{
  label: string; // what the chart shows, for screen readers
  bars: { key: string; label: string; value: number; text: string; to?: string; current?: boolean }[];
}>();

const max = computed(() => Math.max(0, ...props.bars.map((b) => b.value)));
const width = (v: number) => (max.value > 0 ? Math.round((v / max.value) * 1000) / 10 : 0) + "%";
</script>

<template>
  <table class="bars" :aria-label="label">
    <tbody>
      <tr v-for="b in bars" :key="b.key" :class="{ current: b.current }">
        <th scope="row">
          <RouterLink v-if="b.to" :to="b.to">{{ b.label }}</RouterLink>
          <template v-else>{{ b.label }}</template>
        </th>
        <td class="bar"><svg aria-hidden="true"><rect :width="width(b.value)" height="100%" /></svg></td>
        <td class="num">{{ b.text }}</td>
      </tr>
    </tbody>
  </table>
</template>
