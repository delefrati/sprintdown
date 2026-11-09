<script setup lang="ts">
// SprintActions are the board's options to close, start and reopen sprints. A
// read-only board has none.
import { computed, ref, shallowRef } from "vue";
import { sendChange } from "../moves";
import { activeSprint, lastClosed } from "../sprintActions";
import { loadedBoard as b } from "../store";
import type { Sprint } from "../types";
import SprintDialog from "./SprintDialog.vue";

// sprint is the one the board shows.
const props = defineProps<{ sprint: string }>();

const active = computed(() => activeSprint(b.value));
const shown = computed(() => b.value.sprints.find((s) => String(s.number) === props.sprint));
const canClose = computed(() => !!active.value && shown.value?.number === active.value.number);
const canStart = computed(() => !active.value);
const reopenable = computed(() => (shown.value && lastClosed(b.value)?.number === shown.value.number ? shown.value : undefined));
const whyNotReopen = computed(() => (active.value ? `Sprint ${active.value.number} is active: close it first` : ""));

const dialog = ref<"" | "close" | "start" | "reopen">("");
// closing is the sprint the dialog opened for. It's kept apart from active, which
// changes under the dialog when the board reloads after the close.
const closing = shallowRef<Sprint>();
function askToClose() {
  closing.value = active.value;
  dialog.value = "close";
}
const busy = ref(false);
const error = ref("");

async function reopen(sp: Sprint) {
  busy.value = true;
  error.value = "";
  try {
    const { notice } = await sendChange("/api/sprints/reopen", { number: sp.number, state: sp.state, start: sp.start, end: sp.end, goal: sp.goal },
      { failed: "Couldn't reopen the sprint", done: "Reopened the sprint" });
    if (notice?.kind === "error") error.value = notice.text;
    else dialog.value = "";
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <div v-if="b.local" class="sprint-actions">
    <button v-if="canClose" type="button" class="close-sprint" @click="askToClose">Close sprint</button>
    <button v-if="canStart" type="button" class="start-sprint" @click="dialog = 'start'">Start sprint</button>
    <button v-if="reopenable" type="button" class="reopen-sprint" :disabled="!!whyNotReopen" :title="whyNotReopen" @click="dialog = 'reopen'">Reopen sprint</button>
    <span v-if="reopenable && whyNotReopen" class="muted why-not">{{ whyNotReopen }}.</span>

    <SprintDialog v-if="dialog === 'close'" :closing="closing" @done="dialog = ''" />
    <SprintDialog v-else-if="dialog === 'start'" @done="dialog = ''" />
    <div v-else-if="dialog === 'reopen' && reopenable" class="dialog-back">
      <form class="dialog reopen-dialog" role="dialog" aria-modal="true" aria-label="Reopen sprint" @submit.prevent="reopen(reopenable!)">
        <p>Reopen Sprint {{ reopenable.number }}? It becomes the active sprint again. Tickets that left it stay where they went.</p>
        <p v-if="error" class="banner error">{{ error }}</p>
        <div class="dialog-buttons">
          <button type="submit" :disabled="busy">{{ busy ? "Working…" : "Reopen sprint" }}</button>
          <button type="button" :disabled="busy" @click="dialog = ''">Cancel</button>
        </div>
      </form>
    </div>
  </div>
</template>
