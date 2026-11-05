<script setup lang="ts">
import { watchEffect } from "vue";
import { RouterLink, RouterView, useRoute } from "vue-router";
import { board, offline, NO_TOKEN } from "./store";

const route = useRoute();

// The page is named after the repo, except ticket pages, which use the
// ticket's title.
watchEffect(() => {
  if (board.value && route.name !== "ticket") document.title = board.value.name + " · sprintdown";
});
</script>

<template>
  <header>
    <RouterLink class="brand" to="/board">sprintdown</RouterLink>
    <span id="repo-name">{{ board?.name }}</span>
    <nav>
      <RouterLink to="/board" active-class="active">Board</RouterLink>
      <RouterLink to="/backlog" active-class="active">Backlog</RouterLink>
    </nav>
  </header>
  <div id="banners">
    <div v-if="offline" class="banner error">{{ offline === NO_TOKEN ? offline : offline + " Retrying…" }}</div>
    <template v-if="board">
      <div v-if="board.error" class="banner error">
        The files changed but couldn't be reloaded: {{ board.error }}. Showing the last good load.
      </div>
      <div v-if="board.pull_error" class="banner warn">
        Can't pull the latest changes, so the board shows the branch as of the last pull that worked:
        {{ board.pull_error.replace(/\.$/, "") }}. Retrying…
      </div>
      <details v-if="board.problems.length" class="banner warn">
        <summary>
          {{ board.problems.length === 1 ? "1 problem in the tickets" : board.problems.length + " problems in the tickets" }}
        </summary>
        <ul>
          <li v-for="(p, i) in board.problems" :key="i">
            <code>{{ p.path + (p.line ? ":" + p.line : "") }}</code> {{ p.msg }}
          </li>
        </ul>
      </details>
    </template>
  </div>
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
