<script setup lang="ts">
// SprintStrip is "Drop a card here to move it to", above the board and the List: a
// way to reach a sprint that's collapsed, scrolled out of view or not showing.
// A closed sprint is never in it.
import { computed, ref } from "vue";
import { dragged, dragging, dropOnSprint } from "../moves";
import { loadedBoard as b } from "../store";
import { isClosedSprint, sprintChoices, sprintLabel } from "../tickets";

// except is the sprint the page shows, which needs no target.
const { except } = defineProps<{ except?: string }>();

const targets = computed(() =>
  sprintChoices(b.value, "backlog").map(([v]) => v).filter((v) => v !== except && !isClosedSprint(b.value, v)));

const over = ref("");

// A drop where every card already is changes nothing, so it's no target.
const takes = (sprint: string) => !!dragging.value && dragged.value.some((c) => c.sprint !== sprint);

function dragOver(e: DragEvent, sprint: string) {
  if (!takes(sprint)) return;
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
  over.value = sprint;
}

function dragLeave(e: DragEvent, sprint: string) {
  const into = e.relatedTarget as Node | null;
  if (over.value === sprint && !(into && (e.currentTarget as Node).contains(into))) over.value = "";
}

function drop(e: DragEvent, sprint: string) {
  if (!takes(sprint)) return;
  const cards = dragged.value;
  e.preventDefault();
  dragging.value = null;
  over.value = "";
  dropOnSprint(cards, sprint);
}
</script>

<template>
  <div v-if="targets.length" class="sprint-targets" :class="{ dragging }">
    <span class="muted">Drop a card here to move it to</span>
    <div v-for="v in targets" :key="v" class="sprint-target" :class="{ over: over === v }"
      @dragover="dragOver($event, v)" @dragleave="dragLeave($event, v)" @drop="drop($event, v)">
      {{ sprintLabel(v) }}
    </div>
  </div>
</template>
