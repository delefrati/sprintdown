<script setup lang="ts">
import { notices } from "../moves";
</script>

<template>
  <ul v-if="notices.size" class="notices">
    <li v-for="[id, n] in notices" :key="id" class="banner" :class="n.kind">
      <span>{{ n.text }}</span>
      <button type="button" :aria-label="'Dismiss the message about ' + id" @click="notices.delete(id)">×</button>
    </li>
  </ul>
</template>
