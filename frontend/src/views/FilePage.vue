<script setup lang="ts">
// FilePage is a file on a page of its own, where a link to it leads when it's
// opened on its own, such as in a new tab: one kept with a ticket at
// #/file/<path>, and one elsewhere in the repo at #/repo/<path>. It reads the
// file with the token the page keeps, as the ticket page does: a markdown file
// rendered by the server, a shown image from a blob: URL, and any other file
// with only a Download button, which saves it and never opens it (see files.ts).
//
// A markdown file in the repo has its links lead as a body's do (see
// MarkdownBody), and its parts linked as a ticket's are: #/repo/docs/plan.md#steps
// opens it at Steps, and a click on a part's mark puts its link in the address
// bar and scrolls there.
import { computed, nextTick, onUnmounted, shallowRef, watch, watchEffect } from "vue";
import { useRoute, useRouter } from "vue-router";
import { api } from "../api";
import MarkdownBody from "../components/MarkdownBody.vue";
import { fetchFile, fileName, fileRoute, fileURL, isMarkdown, isServed, renderFile, save, shownPath, stayOnPage } from "../files";
import { findPart, keepInView, partName, showPart } from "../parts";

type Shown =
  | { kind: "loading" }
  | { kind: "markdown"; html: string }
  | { kind: "image"; src: string }
  | { kind: "other" }
  | { kind: "missing" }
  | { kind: "error"; text: string };

const route = useRoute();
const router = useRouter();
// rel names the file as files.ts does: /<path> for one in the repo.
const rel = computed(() => (route.name === "repo" ? "/" : "") + [route.params.path].flat().join("/"));
const name = computed(() => fileName(rel.value));
const shown = shallowRef<Shown>({ kind: "loading" });
const error = shallowRef("");
const made: string[] = [];

function blobURL(blob: Blob): string {
  const u = URL.createObjectURL(blob);
  made.push(u);
  return u;
}

const cantReach = "can't reach the sprintdown server";

async function load(path: string): Promise<Shown> {
  if (!isServed(path)) return { kind: "missing" };
  if (isMarkdown(fileName(path))) {
    const html = await renderFile(path);
    if (html !== null) return { kind: "markdown", html };
  }
  try {
    const res = await api(fileURL(path), { method: "HEAD" });
    if (res.status === 404) return { kind: "missing" };
    if (!res.ok) return { kind: "error", text: `Couldn't read ${fileName(path)}: the server answered ${res.status}.` };
    if (!(res.headers.get("Content-Type") ?? "").startsWith("image/")) return { kind: "other" };
    return { kind: "image", src: blobURL(await fetchFile(path)) };
  } catch {
    return { kind: "error", text: `Couldn't read ${fileName(path)}: ${cantReach}.` };
  }
}

watchEffect(async () => {
  const path = rel.value;
  document.title = name.value + " · sprintdown";
  shown.value = { kind: "loading" };
  error.value = "";
  const s = await load(path);
  if (path === rel.value) shown.value = s;
});

const canDownload = computed(() => !["missing", "loading"].includes(shown.value.kind));

async function download() {
  error.value = "";
  try {
    save(document, blobURL(await fetchFile(rel.value)), name.value);
  } catch {
    error.value = `Couldn't download ${name.value}: it isn't in the repo, or ${cantReach}.`;
  }
}

// A link to a part opens the file there once it has rendered, and says so when
// the part isn't in it, as the ticket page does.
const missingPart = shallowRef("");
let body: HTMLElement | null = null;
let partDue = true;
let stopKeeping = () => {};
function goToPart() {
  stopKeeping();
  stopKeeping = () => {};
  const part = partName(route.hash);
  missingPart.value = "";
  if (!part || !body) return;
  const el = findPart(body, part);
  if (el) {
    showPart(el);
    stopKeeping = keepInView(el, body);
  } else {
    missingPart.value = part;
  }
}
function rendered(el: HTMLElement | null) {
  body = el;
  if (partDue && el) {
    partDue = false;
    goToPart();
  }
}
watch(() => route.path, () => { partDue = true; });
watch(() => route.hash, () => {
  if (route.name !== "repo" && route.name !== "file") return;
  void nextTick(goToPart);
});

// A click on a part's mark, or on a link to a part in the file, puts the
// part's link in the address bar, and scrolls there.
function openPart(part: string) {
  if (partName(route.hash) === part) goToPart();
  else void router.push(fileRoute(rel.value) + "#" + part);
}

onUnmounted(() => {
  stopKeeping();
  for (const u of made) URL.revokeObjectURL(u);
});
</script>

<template>
  <article class="file-page">
    <div class="file-head">
      <h1>{{ name }}</h1>
      <button v-if="canDownload" type="button" class="download" @click="download">Download</button>
    </div>
    <p v-if="error" class="banner error">{{ error }}</p>
    <p v-if="missingPart" class="banner warn missing-part">
      The link leads to #{{ missingPart }}, which isn't in this file now: its heading may have been renamed.
    </p>
    <p v-if="shown.kind === 'loading'" class="muted">Loading…</p>
    <!-- Rendered by the server from markdown, with raw HTML left out. -->
    <MarkdownBody v-else-if="shown.kind === 'markdown'" :html="shown.html" :page="fileRoute(rel)"
      @click="stayOnPage" @open-part="openPart" @rendered="rendered" />
    <img v-else-if="shown.kind === 'image'" class="file-image" :src="shown.src" :alt="name">
    <p v-else-if="shown.kind === 'other'" class="muted">{{ name }} isn't shown in the page. Download saves it.</p>
    <p v-else-if="shown.kind === 'missing'" class="muted">Missing: {{ shownPath(rel) }} isn't in the repo.</p>
    <p v-else class="banner error">{{ shown.text }}</p>
  </article>
</template>
