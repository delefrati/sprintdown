<script setup lang="ts">
// ServerMessages are the messages about the server, shown on every page: it
// can't be reached or the token is old, the files couldn't be reloaded, a pull
// failed, and the checker's problems.
import { board, offline, NO_TOKEN } from "../store";
</script>

<template>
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
</template>
