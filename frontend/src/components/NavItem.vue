<script setup lang="ts">
// NavItem is one link in the navigation: its icon, if it has one, and its
// label. On a narrow window the stylesheet hides the label of a link with an
// icon from sight only, so it's still the link's name for screen readers, and
// its title shows it on hover.
import { RouterLink } from "vue-router";
import type { NavLink } from "../pages";

defineProps<{ link: NavLink }>();
</script>

<template>
  <RouterLink :to="link.to" active-class="active" :class="{ 'has-icon': link.icon }" :title="link.icon ? link.label : undefined">
    <svg v-if="link.icon" class="nav-icon" viewBox="0 0 24 24" aria-hidden="true"><path :d="link.icon" /></svg>
    <span class="nav-label">{{ link.label }}</span>
  </RouterLink>
</template>
