<script setup lang="ts">
// AutoPull is the board's switch that keeps the user's clone up to date by
// itself, with why it isn't pulling, if so. The switch is the server's, so every
// tab shows the same (see design.md). A read-only board has no local, so no switch.
import { computed, ref, shallowRef } from "vue";
import { postChange, type Notice } from "../moves";
import { board } from "../store";

const local = computed(() => board.value?.local);
const saving = ref(false);
const failed = shallowRef<Notice | null>(null);
async function set(on: boolean) {
  saving.value = true;
  try {
    failed.value = await postChange("/api/auto-pull", { on }, { failed: "Couldn't change Auto-pull", done: "Changed Auto-pull" });
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <div v-if="local" class="auto-pull">
    <button type="button" class="auto-pull-switch" :class="{ on: local.auto_pull }" role="switch" :aria-checked="local.auto_pull"
      :disabled="saving" :title="`While this is on and the page is open, your clone fast-forwards to ${local.remote} by itself. It moves the whole branch, and never commits, rebases, resets or stashes.`"
      @click="set(!local.auto_pull)">
      Auto-pull: {{ local.auto_pull ? "on" : "off" }}
    </button>
    <span v-if="local.auto_pull && local.auto_pull_why" class="muted">Not pulling: {{ local.auto_pull_why.replace(/\.$/, "") }}.</span>
    <span v-if="failed" :class="['banner', failed.kind]">{{ failed.text }}</span>
  </div>
</template>
