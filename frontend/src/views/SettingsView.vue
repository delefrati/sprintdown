<script setup lang="ts">
// SettingsView is #/settings: this browser's theme, the switches about this clone,
// and what this serve is using. There are no accounts, so the choices are this
// browser's or this clone's, and nothing here writes sprintdown.yml.
import { computed, ref, shallowRef, watch } from "vue";
import { api } from "../api";
import SyncSwitch from "../components/SyncSwitch.vue";
import { board } from "../store";
import { applyTheme, readTheme, saveTheme, storageWorks, THEMES, type Theme } from "../theme";
import { pullWhy, pushWhy } from "../tickets";
import type { Person, Settings } from "../types";

const storage = () => localStorage;
const theme = ref<Theme>(readTheme(storage));
const keeps = ref(storageWorks(storage));
function choose(next: Theme) {
  theme.value = next;
  applyTheme(document.documentElement, next);
  keeps.value = saveTheme(storage, next);
}

const local = computed(() => board.value?.local);

const settings = shallowRef<Settings | null>(null);
const failed = ref("");
async function load() {
  try {
    const res = await api("/api/settings");
    if (!res.ok) throw new Error(`the server answered ${res.status}`);
    settings.value = await res.json();
    failed.value = "";
  } catch (err) {
    failed.value = (err as Error).message;
  }
}
// The settings can change with the board, as the settings file is on the branch.
watch(board, load, { immediate: true });

const list = (v: string[] | null) => (v?.length ? v.join(", ") : "none");
// people is the people setting as the file writes it: "alice: Alice Smith, bo".
const people = (v: Person[] | null) => list(v?.map((p) => (p.name ? `${p.handle}: ${p.name}` : p.handle)) ?? null);
const rows = computed<[string, string][]>(() => {
  const s = settings.value;
  if (!s) return [];
  return [
    ["settings file", s.settings_file || "none"],
    ["repo", s.repo],
    ["tickets_dir", s.tickets_dir],
    ["sprints_file", s.sprints_file],
    s.id_pattern ? ["id_pattern", s.id_pattern] : ["id_prefix", s.id_prefix],
    ["statuses", list(s.statuses)],
    ["done_statuses", list(s.done_statuses)],
    ["cancelled_statuses", list(s.cancelled_statuses)],
    ["branch", s.branch],
    ["remote", s.remote],
    ["avatar_url", s.avatar_url || "none"],
    ["people", people(s.people)],
    ["modules", list(s.modules)],
    ["required_fields", list(s.required_fields)],
    ["required_text", list(s.required_text)],
    ["allowed_points", s.allowed_points?.length ? s.allowed_points.join(", ") : "any"],
    ["rules_from", s.rules_from ? String(s.rules_from) : "every ticket"],
    ["port", String(s.port)],
    ["no_push", String(s.no_push)],
    ["pull_every", s.pull_every],
  ];
});
</script>

<template>
  <div class="settings">
    <h1>Settings</h1>

    <section>
      <h2>Theme</h2>
      <div class="theme-choice" role="radiogroup" aria-label="Theme">
        <label v-for="t in THEMES" :key="t.value">
          <input type="radio" name="theme" :value="t.value" :checked="theme === t.value" @change="choose(t.value)">
          {{ t.label }}
        </label>
      </div>
      <p v-if="!keeps" class="muted theme-not-kept">This browser isn't keeping settings, so this choice won't be kept after a reload.</p>
    </section>

    <section>
      <h2>This clone</h2>
      <template v-if="local">
        <SyncSwitch name="Auto-pull" path="/api/auto-pull" :on="!!local.auto_pull" :why="pullWhy(local)">
          While this is on and the page is open, your clone fast-forwards to {{ local.remote }} by itself. It moves the
          whole branch, and never commits, rebases, resets or stashes.
        </SyncSwitch>
        <SyncSwitch name="Auto-push" path="/api/auto-push" :on="!!local.auto_push" :disabled="local.no_push" :why="pushWhy(local)">
          <template v-if="local.no_push">Off, because this board doesn't push.</template>
          <template v-else>
            While this is on and the page is open, the commits you made in your clone go to {{ local.remote }} by
            themselves. Turning it on pushes at once, if your clone has commits not pushed yet. It only pushes: it never
            commits, pulls, rebases, resets or stashes.
          </template>
        </SyncSwitch>
      </template>
      <p v-else class="muted read-only">
        Auto-pull and Auto-push aren't offered, as this board is read-only<template v-if="board?.read_only">:
          {{ board.read_only.replace(/\.$/, "") }}</template>.
      </p>
    </section>

    <section>
      <h2>This board</h2>
      <p class="muted">These are in effect for this <code>serve</code>. They change in the settings file, or when starting <code>serve</code>.</p>
      <p v-if="failed" class="banner error">Can't show the settings: {{ failed }}.</p>
      <table v-if="rows.length">
        <tr v-for="[name, value] in rows" :key="name"><th scope="row">{{ name }}</th><td>{{ value }}</td></tr>
      </table>
    </section>
  </div>
</template>
