<script setup lang="ts">
// UndoNotice says what the last Ctrl+Z did, on every page, since the change it
// undid may have been made on another (see undo.ts).
import { undoNotice } from "../undo";
</script>

<template>
  <ul v-if="undoNotice" class="notices undo-notice">
    <li class="banner" :class="undoNotice.kind">
      <span>{{ undoNotice.text }}</span>
      <button type="button" aria-label="Dismiss the message about the undo" @click="undoNotice = null">×</button>
    </li>
  </ul>
</template>
