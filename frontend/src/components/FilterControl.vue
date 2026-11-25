<script setup lang="ts">
// FilterControl is the board's and the List's Filter button: a panel with a
// group of checkboxes for each filter, and a chip for each value checked, with
// a × that takes it out. A team's own fields are under More (see design.md,
// Filters on the board and the List).
import { computed, onUnmounted, ref, watch } from "vue";
import { label, pickCount, picksOf, type PickKey, type Picks } from "../filters";

// Group is one filter in the panel: its values and their labels, as
// [value, label], a note on what none checked shows, if it's not all, and
// more for a team's own field, which goes under More.
export interface Group {
  key: PickKey;
  options: [string, string][];
  none?: string;
  more?: boolean;
}

const { groups, picks } = defineProps<{ groups: Group[]; picks: Picks }>();
const emit = defineEmits<{ toggle: [key: PickKey, value: string] }>();

const open = ref(false);
const el = ref<HTMLElement | null>(null);
const count = computed(() => pickCount(picks));
const main = computed(() => groups.filter((g) => !g.more));
const more = computed(() => groups.filter((g) => g.more));

// chips are the values checked, in the panel's order, with their labels. A
// value the panel doesn't offer is left out of the filter by the view, so it
// has no chip either.
const chips = computed(() => groups.flatMap((g) => g.options
  .filter(([v]) => picksOf(picks, g.key).includes(v))
  .map(([v, text]) => ({ key: g.key, value: v, text: `${label(g.key)}: ${text}` }))));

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
      <template v-for="(list, i) in [main, more]" :key="i">
        <h3 v-if="i && list.length" class="filter-more">More</h3>
        <fieldset v-for="g in list" :key="g.key" :class="'filter-' + g.key">
          <legend>{{ label(g.key) }}<span v-if="g.none" class="muted"> · none checked: {{ g.none }}</span></legend>
          <label v-for="[v, text] in g.options" :key="v">
            <input type="checkbox" :name="g.key" :value="v" :checked="picksOf(picks, g.key).includes(v)" @change="emit('toggle', g.key, v)">
            {{ text }}
          </label>
        </fieldset>
      </template>
    </div>
    <span v-for="c in chips" :key="c.key + ':' + c.value" class="chip">{{ c.text }}<button type="button" class="chip-remove"
      :aria-label="'Remove ' + c.text" @click="emit('toggle', c.key, c.value)">×</button></span>
  </div>
</template>
