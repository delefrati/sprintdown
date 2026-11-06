<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from "vue";
import { placeTickets, refuseHeld } from "../moves";
import { menu, menuItems, selectedTickets, type MenuItem } from "../selection";
import { loadedBoard, sortedTickets } from "../store";
import type { PlaceAll } from "../types";

// list is what a card's own list is on this page (see menuItems).
const { list } = defineProps<{ list: PlaceAll["list"] }>();

const items = computed(() => (menu.value ? menuItems(loadedBoard.value, selectedTickets.value, sortedTickets.value, list) : []));

const el = ref<HTMLElement | null>(null);
const at = ref({ left: "0", top: "0" });

function close() {
  menu.value = null;
}

// A selected card the user's clone changed refuses the action, even if the action
// would skip it.
function run(item: MenuItem) {
  close();
  if (!refuseHeld(selectedTickets.value)) placeTickets(item.sent, item.where);
}

// A press outside closes the menu, and so does anything that moves the cards under it.
function pressed(e: Event) {
  if (!el.value?.contains(e.target as Node)) close();
}

function listen(on: boolean) {
  const change = on ? window.addEventListener : window.removeEventListener;
  change("mousedown", pressed);
  change("scroll", close, true);
  change("resize", close);
  change("blur", close);
}

// Open, it stays on the page, however near the edge it was asked for.
watch(menu, async (m, was) => {
  if (!!m !== !!was) listen(!!m);
  if (!m) return;
  at.value = { left: m.x + "px", top: m.y + "px" };
  await nextTick();
  const box = el.value?.getBoundingClientRect();
  if (!box) return;
  at.value = {
    left: Math.max(0, Math.min(m.x, window.innerWidth - box.width)) + "px",
    top: Math.max(0, Math.min(m.y, window.innerHeight - box.height)) + "px",
  };
  el.value?.querySelector<HTMLElement>("button:enabled")?.focus();
});

onUnmounted(() => listen(false));
</script>

<template>
  <div v-if="menu" ref="el" class="selection-menu" role="group" aria-label="Selected cards" :style="at" @contextmenu.prevent>
    <button v-for="item in items" :key="item.label" type="button" :disabled="!!item.why" @click="run(item)">
      {{ item.label }}<span v-if="item.why" class="why">{{ item.why }}</span>
    </button>
  </div>
</template>
