<script setup lang="ts">
// ServerMessages are the messages about the server, shown on every page: it
// can't be reached or the token is old, the files couldn't be reloaded, a pull
// failed, a module the settings switch on that this build doesn't have, what
// the user's clone has that isn't pushed, and the checker's problems.
import { computed, ref, shallowRef, watch } from "vue";
import { RouterLink } from "vue-router";
import { postChange, type Notice } from "../moves";
import { board, offline, NO_TOKEN } from "../store";
import { heldText, syncLabel, syncNote, ticketCount, ticketPath } from "../tickets";

// held are the tickets that show as the user's clone has them, and changed
// how many.
const held = computed(() => board.value?.tickets.filter((t) => t.local) ?? []);
const changed = computed(() => held.value.length);
const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

// The Sync button brings the clone level with the remote's branch, from the
// commit the board showed, when that's safe (see design.md).
const syncing = ref(false);
const synced = shallowRef<Notice | null>(null);
// A switch is about to do what the button would, so the button would only flash.
const syncsItself = computed(() => {
  const l = board.value?.local;
  const pulls = !!l?.auto_pull && !l.auto_pull_why && !l.sync_out;
  const pushes = !!l?.auto_push && !l.auto_push_why && !!l.sync_out && !l.sync_in;
  return pulls || pushes;
});
// A message about a sync is about the commit it was for.
watch(() => board.value?.local?.sync_commit, () => { synced.value = null; });
async function sync(commit: string) {
  syncing.value = true;
  try {
    synced.value = await postChange("/api/sync", { commit }, { failed: "Couldn't sync", done: "Synced" });
  } finally {
    syncing.value = false;
  }
}
</script>

<template>
  <div id="banners">
    <div v-if="offline" class="banner error">{{ offline === NO_TOKEN ? offline : offline + " Retrying…" }}</div>
    <template v-if="board">
      <div v-if="board.error" class="banner error">
        The files changed but couldn't be reloaded: {{ board.error }}. Showing the last good load.
      </div>
      <div v-if="board.modules_message" class="banner warn">{{ capitalize(board.modules_message) }}.</div>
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
        <ul class="held">
          <li v-for="t in held" :key="t.path">
            <RouterLink :to="ticketPath(t.id)">{{ t.id || t.path }}</RouterLink>
            <template v-if="heldText(t)">: {{ heldText(t) }}</template>
            <template v-if="t.local?.push">. To push it: <code>{{ t.local.push }}</code></template>
            <template v-if="t.local?.discard">, or to discard it: <code>{{ t.local.discard }}</code></template>
          </li>
        </ul>
      </div>
      <div v-if="board.local?.set_aside_error" class="banner warn">
        Can't tell whether commits were set aside: {{ board.local.set_aside_error }}.
      </div>
      <div v-if="board.local?.set_aside?.length" class="banner warn set-aside">
        Moves that no longer applied on {{ board.local.remote }} were set aside, so the board doesn't show them.
        They're kept in your clone until you delete them.
        <ul>
          <li v-for="a in board.local.set_aside" :key="a.ref">
            <code>{{ a.ref }}</code>
            <template v-if="a.error">: can't read its commits: {{ a.error }}.</template>
            <template v-else-if="!a.commits?.length">: {{ board.local.remote }} has all its commits now.</template>
            <ul v-else>
              <li v-for="(c, i) in a.commits" :key="i">{{ c }}</li>
            </ul>
            <div>To get them back: <code>{{ a.get_back }}</code></div>
            <div>Then, or to drop them: <code>{{ a.delete }}</code></div>
          </li>
        </ul>
        <div>
          If a commit conflicts, fix the file, run <code>git add</code> on it and
          <code>git cherry-pick --continue</code>, then <code>git push</code>.
        </div>
      </div>
      <div v-if="board.local?.sync_commit && !syncsItself" class="banner sync">
        <button type="button" :disabled="syncing" @click="sync(board.local.sync_commit)">
          {{ syncing ? "Syncing…" : syncLabel(board.local) }}
        </button>
        <span v-if="syncNote(board.local)" class="muted">{{ syncNote(board.local) }}</span>
      </div>
      <div v-else-if="board.local?.sync_blocked" class="banner sync muted">Can't sync from here: {{ board.local.sync_blocked }}.</div>
      <div v-if="synced" :class="['banner', synced.kind]">{{ synced.text }}</div>
      <details v-if="board.problems.length" class="banner warn">
        <summary>
          {{ board.problems.length === 1 ? "1 problem in the tickets" : board.problems.length + " problems in the tickets" }}
        </summary>
        <ul>
          <li v-for="(p, i) in board.problems" :key="i">
            <code>{{ p.path + (p.line ? ":" + p.line : "") }}</code> {{ p.msg }}
            <span v-if="p.local" class="pill wait">not pushed</span>
          </li>
        </ul>
      </details>
    </template>
  </div>
</template>
