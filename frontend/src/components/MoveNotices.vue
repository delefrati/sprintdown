<script setup lang="ts">
import { RouterLink } from "vue-router";
import { notices } from "../moves";
import { ticketPath } from "../tickets";
</script>

<template>
  <ul v-if="notices.size" class="notices">
    <li v-for="[id, n] in notices" :key="id" class="banner" :class="n.kind">
      <span>{{ n.text }}<template v-if="n.link">{{ " " }}<RouterLink :to="ticketPath(n.link)">{{ n.link }}</RouterLink></template></span>
      <button type="button" :aria-label="'Dismiss the message about ' + id" @click="notices.delete(id)">×</button>
    </li>
  </ul>
</template>
