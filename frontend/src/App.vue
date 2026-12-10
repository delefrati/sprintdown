<script setup lang="ts">
// App is the shell every page shows in: the header with the project and the
// navigation, the server's messages, and the page.
import { computed, onMounted, onUnmounted, watchEffect } from "vue";
import { RouterLink, RouterView, useRoute, useRouter } from "vue-router";
import NavItem from "./components/NavItem.vue";
import ProjectName from "./components/ProjectName.vue";
import ServerMessages from "./components/ServerMessages.vue";
import UndoNotice from "./components/UndoNotice.vue";
import { navLinks } from "./pages";
import { board, filterFields } from "./store";
import { sharedQuery } from "./filters";
import { onUndoKey } from "./undo";

const route = useRoute();
const links = navLinks(useRouter());
// FILTERED are the views with the shared filters: going from one to the other
// keeps the search and every filter but the status.
const FILTERED = new Set(["board", "list"]);
const mainLinks = computed(() => {
  const shared = FILTERED.has(String(route.name)) ? sharedQuery(route.query, filterFields.value) : "";
  return links.value.filter((l) => l.group === "main")
    .map((l) => (shared && FILTERED.has(l.name) ? { ...l, to: l.to + "?" + shared } : l));
});
const pluginLinks = computed(() => links.value.filter((l) => l.group === "plugins"));

// The page is named after the repo, except ticket pages, which use the
// ticket's title, and a file's page, which uses its name.
watchEffect(() => {
  if (board.value && route.name !== "ticket" && route.name !== "file" && route.name !== "repo") document.title = board.value.name + " · sprintdown";
});

// Ctrl+Z, or Cmd+Z, undoes the last change made here, on any page.
onMounted(() => document.addEventListener("keydown", onUndoKey));
onUnmounted(() => document.removeEventListener("keydown", onUndoKey));
</script>

<template>
  <header>
    <RouterLink class="brand" to="/board">sprintdown</RouterLink>
    <ProjectName />
    <nav>
      <NavItem v-for="l in mainLinks" :key="l.name" :link="l" />
      <span v-if="pluginLinks.length" class="nav-group plugins">
        <NavItem v-for="l in pluginLinks" :key="l.name" :link="l" />
      </span>
    </nav>
  </header>
  <ServerMessages />
  <UndoNotice />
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
