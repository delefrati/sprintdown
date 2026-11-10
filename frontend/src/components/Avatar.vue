<script setup lang="ts">
// Avatar is an owner's round badge, with "Name (@handle)" as its tooltip, or
// @handle without a name: the picture from avatar_url when the board has one
// and it loads, else the initials, from the name when there is one. Its colour
// comes from the handle, so a name doesn't change it. No owner is an empty
// dashed circle.
import { computed, ref, watch } from "vue";
import { avatarURL, colour, initials } from "../avatar";
import { board, names } from "../store";
import { ownerName, ownerText } from "../tickets";

const props = defineProps<{ owner: string }>();

const url = computed(() => avatarURL(board.value?.avatar_url, props.owner));
const failed = ref(false); // the picture didn't load, as when offline
watch(url, () => { failed.value = false; });
const text = computed(() => ownerText(props.owner, names.value));
const letters = computed(() => initials(ownerName(props.owner, names.value) || props.owner));
</script>

<template>
  <span v-if="!owner" class="avatar none" title="Unassigned" aria-label="Unassigned"></span>
  <img v-else-if="url && !failed" class="avatar" :src="url" :alt="text" :title="text" @error="failed = true">
  <span v-else :class="['avatar', colour(owner)]" :title="text" :aria-label="text">{{ letters }}</span>
</template>
