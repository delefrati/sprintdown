<script setup lang="ts">
// FilterControl is the board's and the List's Filter button: a panel with a
// group of checkboxes for each filter, and a chip for each value checked, with
// a × that takes it out (see design.md, The board's filters).
import { computed, onUnmounted, ref, watch } from "vue";
import { LABELS, pickCount, type PickKey, type Picks } from "../filters";

// Group is one filter in the panel: its values and their labels, as
// [value, label], and a note on what none checked shows, if it's not all.
export interface Group {
  key: PickKey;
  options: [string, string][];
  none?: string;
}

const { groups, picks } = defineProps<{ groups: Group[]; picks: Picks }>();
const emit = defineEmits<{ toggle: [key: PickKey, value: string] }>();

const open = ref(false);
const el = ref<HTMLElement | null>(null);
const count = computed(() => pickCount(picks));

// chips are the values checked, in the panel's order, with their labels. A
// value the panel doesn't offer is left out of the filter by the view, so it
// has no chip either.
const chips = computed(() => groups.flatMap((g) => g.options
  .filter(([v]) => picks[g.key].includes(v))
  .map(([v, label]) => ({ key: g.key, value: v, text: `${LABELS[g.key]}: ${label}` }))));

// A press outside the control, or Escape, closes the panel.
function pressed(e: Event) {
  if (!el.value?.contains(e.target as Node)) open.value = false;
}
function key(e: KeyboardEvent) {
  if (e.key === "Escape") open.value = false;
}
function listen(on: boolean) {
  const change = (on ? document.addEventListener : document.removeEventListener).bind(document);
  change("mousedown", pressed);
  change("keydown", key);
}
watch(open, listen);
onUnmounted(() => listen(false));
</script>

<template>
  <div ref="el" class="filter-control">
    <button type="button" class="filter-button" :class="{ on: count }" aria-haspopup="true" :aria-expanded="open"
      @click="open = !open">Filter<template v-if="count"> · {{ count }}</template></button>
    <div v-if="open" class="filter-panel" role="group" aria-label="Filters">
      <fieldset v-for="g in groups" :key="g.key" :class="'filter-' + g.key">
        <legend>{{ LABELS[g.key] }}<span v-if="g.none" class="muted"> · none checked: {{ g.none }}</span></legend>
        <label v-for="[v, text] in g.options" :key="v">
          <input type="checkbox" :name="g.key" :value="v" :checked="picks[g.key].includes(v)" @change="emit('toggle', g.key, v)">
          {{ text }}
        </label>
      </fieldset>
    </div>
    <span v-for="c in chips" :key="c.key + ':' + c.value" class="chip">{{ c.text }}<button type="button" class="chip-remove"
      :aria-label="'Remove ' + c.text" @click="emit('toggle', c.key, c.value)">×</button></span>
  </div>
</template>
