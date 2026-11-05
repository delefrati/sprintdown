<script setup lang="ts">
// ServerMessages are the messages about the server, shown on every page: it
// can't be reached or the token is old, the files couldn't be reloaded, a pull
// failed, what the user's clone has that isn't pushed, and the checker's
// problems.
import { computed } from "vue";
import { board, offline, NO_TOKEN } from "../store";
import { ticketCount } from "../tickets";

// changed is how many tickets show as the user's clone has them.
const changed = computed(() => board.value?.tickets.filter((t) => t.local).length ?? 0);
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
      <div v-if="board.local?.error" class="banner warn">
        {{ board.local.error }}, so the board shows only what's pushed to {{ board.local.remote }}.
      </div>
      <div v-else-if="board.local?.other_branch" class="banner warn">
        Your clone is on {{ board.local.branch ? "branch " + board.local.branch : "a detached HEAD" }}, so the board
        shows {{ board.local.remote }} only, without that branch's changes.
      </div>
      <div v-else-if="board.local && changed" class="banner warn">
        {{ ticketCount(changed) }} changed in your clone and not pushed to {{ board.local.remote }}.
        They're marked, and can't move until you push or discard the change.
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
