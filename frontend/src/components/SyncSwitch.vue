<script setup lang="ts">
// SyncSwitch is one of the switches about the user's clone. The switch is the
// server's, so every tab shows the same.
import { ref, shallowRef } from "vue";
import { postChange, type Notice } from "../moves";

const props = defineProps<{
  name: string;
  path: string;
  on: boolean;
  disabled?: boolean;
  why?: string;
}>();
const saving = ref(false);
const failed = shallowRef<Notice | null>(null);
async function set(on: boolean) {
  saving.value = true;
  try {
    failed.value = await postChange(props.path, { on }, { failed: `Couldn't change ${props.name}`, done: `Changed ${props.name}` });
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <div class="sync-switch-row">
    <div class="sync-switch-head">
      <button type="button" class="sync-switch" :class="{ on }" role="switch" :aria-checked="on"
        :disabled="saving || disabled" @click="set(!on)">
        {{ name }}: {{ on ? "on" : "off" }}
      </button>
      <span v-if="why" class="muted why">{{ why }}</span>
      <span v-if="failed" :class="['banner', failed.kind]">{{ failed.text }}</span>
    </div>
    <p class="muted"><slot /></p>
  </div>
</template>
