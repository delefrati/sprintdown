<script setup lang="ts">
// StepChart draws lines that keep their value until the next change, such as
// the points left in a sprint, as SVG over a time range. Colours come from
// each line's class in style.css, so nothing sets a style attribute.
import { computed } from "vue";
import { timeTicks, valueTicks, type Range } from "../charts";

const props = defineProps<{
  label: string; // what the chart shows, for screen readers
  range: Range;
  lines: { name: string; cls: string; points: { time: number; value: number }[] }[];
}>();

const W = 640, H = 220, LEFT = 40, RIGHT = 12, TOP = 10, BOTTOM = 26;
const r1 = (n: number) => Math.round(n * 10) / 10;

const yTicks = computed(() => valueTicks(Math.max(0, ...props.lines.flatMap((l) => l.points.map((p) => p.value)))));
const x = (t: number) => {
  const { from, to } = props.range;
  return r1(LEFT + (W - LEFT - RIGHT) * (to > from ? (t - from) / (to - from) : 0));
};
const y = (v: number) => r1(TOP + (H - TOP - BOTTOM) * (1 - v / yTicks.value[yTicks.value.length - 1]!));

const xTicks = computed(() => timeTicks(props.range).map((t) => ({ ...t, x: x(t.time) })));
const paths = computed(() => props.lines.map((l) => ({
  ...l,
  d: l.points.map((p, i) => (i ? `H${x(p.time)}V${y(p.value)}` : `M${x(p.time)},${y(p.value)}`)).join(""),
})));
</script>

<template>
  <figure class="chart">
    <svg :viewBox="`0 0 ${W} ${H}`" role="img" :aria-label="label">
      <g class="grid">
        <template v-for="v in yTicks" :key="v">
          <line :x1="LEFT" :x2="W - RIGHT" :y1="y(v)" :y2="y(v)" />
          <text :x="LEFT - 6" :y="y(v) + 4" text-anchor="end">{{ v }}</text>
        </template>
        <text v-for="t in xTicks" :key="t.time" :x="t.x" :y="H - 8" text-anchor="middle">{{ t.label }}</text>
      </g>
      <path v-for="p in paths" :key="p.name" class="line" :class="p.cls" :d="p.d" />
    </svg>
    <figcaption v-if="lines.length > 1" class="legend">
      <span v-for="l in lines" :key="l.name"><svg class="swatch" viewBox="0 0 10 10"><rect class="line" :class="l.cls" width="10" height="10" /></svg>{{ l.name }}</span>
    </figcaption>
  </figure>
</template>
