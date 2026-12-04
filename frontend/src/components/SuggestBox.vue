<script setup lang="ts">
// SuggestBox is a text box with a list of entries under it, for a field that's
// free text but is usually one of a known few. The list opens with the box and
// shows every entry; once the text changes, only those with what's typed in their
// value or their label, in any case. Down and Up reach an entry, and Enter or a
// click puts its value in the box and closes the list. Enter with no entry
// reached, and Escape with the list closed, are left to the form around it. The
// box that uses it gives the entries, so it knows nothing about what they are.
import { computed, nextTick, ref, watch } from "vue";

export interface Entry {
  value: string;
  label?: string; // shown beside the value, and found by typing too
}

const props = defineProps<{
  id: string; // the list's, for the box to point to
  label: string; // the box's name, for a screen reader
  entries: Entry[];
  current?: string; // the field's value now, marked in the list
  disabled?: boolean;
}>();
const text = defineModel<string>({ required: true });

const input = ref<HTMLInputElement | null>(null);
const list = ref<HTMLElement | null>(null);
const open = ref(true);
// typed is whether the text has changed since the box opened, or since an entry
// was picked. Until it has, every entry shows.
const typed = ref(false);
// active is the value of the entry the keyboard is on, "" for none. It's kept by
// value, so entries that join the list later don't move it.
const active = ref("");

const shown = computed(() => {
  const q = typed.value ? text.value.trim().toLowerCase() : "";
  if (!q) return props.entries;
  return props.entries.filter((e) => e.value.toLowerCase().includes(q) || !!e.label?.toLowerCase().includes(q));
});
const expanded = computed(() => open.value && shown.value.length > 0);
const activeIndex = computed(() => shown.value.findIndex((e) => e.value === active.value));
const optionID = (i: number) => `${props.id}-${i}`;

function close() {
  open.value = false;
  active.value = "";
}

function pick(e: Entry) {
  text.value = e.value;
  typed.value = false;
  close();
}

function typing() {
  typed.value = true;
  open.value = true;
  active.value = "";
}

// move goes to the next entry, or the one before, round the ends; from none,
// Down goes to the first and Up to the last.
function move(by: 1 | -1) {
  const n = shown.value.length;
  if (!n) return;
  const i = activeIndex.value;
  active.value = shown.value[i < 0 ? (by > 0 ? 0 : n - 1) : (i + by + n) % n]!.value;
}

function key(e: KeyboardEvent) {
  if (e.isComposing) return;
  switch (e.key) {
    case "ArrowDown":
    case "ArrowUp":
      e.preventDefault();
      open.value = true;
      move(e.key === "ArrowDown" ? 1 : -1);
      break;
    case "Enter":
      if (expanded.value && activeIndex.value >= 0) {
        e.preventDefault();
        pick(shown.value[activeIndex.value]!);
      }
      break;
    case "Escape":
      if (expanded.value) {
        e.preventDefault();
        e.stopPropagation(); // the form's Escape cancels the edit
        close();
      }
      break;
    case "Tab":
      close();
      break;
  }
}

// The entry the keyboard is on stays in sight in a long list.
watch(active, async () => {
  await nextTick();
  list.value?.querySelector(".active")?.scrollIntoView?.({ block: "nearest" });
});

defineExpose({
  // focus puts the focus in the box with its text selected, so the first key
  // typed replaces it.
  focus() {
    input.value?.focus();
    input.value?.select();
  },
});
</script>

<template>
  <span class="suggest">
    <input ref="input" v-model="text" role="combobox" :aria-label="label" :disabled="disabled" autocomplete="off"
      aria-autocomplete="list" :aria-expanded="expanded" :aria-controls="id"
      :aria-activedescendant="expanded && activeIndex >= 0 ? optionID(activeIndex) : undefined"
      @input="typing" @keydown="key" @blur="close" @focus="open = true" @click="open = true">
    <!-- A press in the list keeps the focus in the box, so picking doesn't close it first. -->
    <ul v-show="expanded" :id="id" ref="list" role="listbox" :aria-label="label" class="suggest-list" @mousedown.prevent>
      <li v-for="(e, i) in shown" :id="optionID(i)" :key="e.value" role="option" :aria-selected="i === activeIndex"
        :class="{ active: i === activeIndex, current: e.value === current }" @click="pick(e)">
        <span class="suggest-value">{{ e.value }}</span>
        <span v-if="e.label" class="suggest-label">{{ e.label }}</span>
        <span v-if="e.value === current" class="suggest-current">current</span>
      </li>
    </ul>
  </span>
</template>
