<script setup lang="ts">
// App is the shell every page shows in: the header with the project and the
// navigation, the server's messages, and the page.
import { computed, watchEffect } from "vue";
import { RouterLink, RouterView, useRoute, useRouter } from "vue-router";
import ProjectName from "./components/ProjectName.vue";
import ServerMessages from "./components/ServerMessages.vue";
import { navLinks } from "./pages";
import { board } from "./store";

const route = useRoute();
const links = navLinks(useRouter());
const mainLinks = computed(() => links.value.filter((l) => l.group === "main"));
const pluginLinks = computed(() => links.value.filter((l) => l.group === "plugins"));

// The page is named after the repo, except ticket pages, which use the
// ticket's title.
watchEffect(() => {
  if (board.value && route.name !== "ticket") document.title = board.value.name + " · sprintdown";
});
</script>

<template>
  <header>
    <RouterLink class="brand" to="/board">sprintdown</RouterLink>
    <ProjectName />
    <nav>
      <RouterLink v-for="l in mainLinks" :key="l.name" :to="l.to" active-class="active">{{ l.label }}</RouterLink>
      <span v-if="pluginLinks.length" class="nav-group plugins">
        <RouterLink v-for="l in pluginLinks" :key="l.name" :to="l.to" active-class="active">{{ l.label }}</RouterLink>
      </span>
    </nav>
  </header>
  <ServerMessages />
  <main>
    <!-- Views render only once the board has loaded, so they can rely on it.
         Keyed by path: a new sprint or ticket starts a fresh view, while the
         backlog's filters, which are in the query, keep the same one. -->
    <RouterView v-if="board" v-slot="{ Component, route: r }">
      <component :is="Component" :key="r.path" />
    </RouterView>
    <p v-else class="muted">Loading…</p>
  </main>
</template>
