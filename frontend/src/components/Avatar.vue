<script setup lang="ts">
// Avatar is an owner's round badge, with @handle as its tooltip: the picture
// from avatar_url when the board has one and it loads, else the initials. No
// owner is an empty dashed circle.
import { computed, ref, watch } from "vue";
import { avatarURL, colour, initials } from "../avatar";
import { board } from "../store";
import { ownerText } from "../tickets";

const props = defineProps<{ owner: string }>();

const url = computed(() => avatarURL(board.value?.avatar_url, props.owner));
const failed = ref(false); // the picture didn't load, as when offline
watch(url, () => { failed.value = false; });
</script>

<template>
  <span v-if="!owner" class="avatar none" title="Unassigned" aria-label="Unassigned"></span>
  <img v-else-if="url && !failed" class="avatar" :src="url" :alt="ownerText(owner)" :title="ownerText(owner)" @error="failed = true">
  <span v-else :class="['avatar', colour(owner)]" :title="ownerText(owner)" :aria-label="ownerText(owner)">{{ initials(owner) }}</span>
</template>
