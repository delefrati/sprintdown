<script setup lang="ts">
// BodyEditor shows a ticket's body, its slot, with an Edit body button, and
// edits the markdown in place, with a preview the server renders as the
// ticket page does. The save carries the body as the page saw it: when the
// file's body changed since, it's a conflict, and both versions show.
// Files pasted, dropped on the body or picked with Attach go with the save, in
// the same commit (see attach.ts); until then the preview and the list show the
// page's own copies, and a conflict keeps them.
// In the preview, a link to a part of the body, or a part's mark, scrolls to
// that part of the preview, without leaving the edit or changing the address:
// the part may not be saved yet.
import { nextTick, ref, shallowRef, watch } from "vue";
import { post } from "../api";
import { useAttach } from "../attach";
import Attachments from "./Attachments.vue";
import MarkdownBody from "./MarkdownBody.vue";
import { sendChange, type Notice } from "../moves";
import { findPart, showPart } from "../parts";
import { ticketPath } from "../tickets";
import { serverIndex } from "../store";
import type { TicketPage } from "../types";

const props = defineProps<{ ticket: TicketPage; locked?: string }>();

const editing = ref(false);
const text = ref("");
const previewing = ref(false);
const preview = ref("");
const busy = ref(false);
const notice = shallowRef<Notice | null>(null);
// base is the body the edit started from, and theirs the file's body when a
// save found it changed. A save after that starts from theirs.
let base = "";
const theirs = ref<string | null>(null);

const area = ref<HTMLTextAreaElement | null>(null);
const picker = ref<HTMLInputElement | null>(null);
const attach = useAttach(text, area);
const { files: newFiles, listed, problem } = attach;

function start() {
  // The server's latest, which a save's answer updates at once, so an edit
  // right after another starts from the body just saved.
  const entry = serverIndex.value.get(props.ticket.id);
  base = (entry ? entry.body : props.ticket.body) ?? ""; // no body is ""
  text.value = base;
  theirs.value = null;
  notice.value = null;
  previewing.value = false;
  attach.clear();
  editing.value = true;
}

// previewed is the text the preview shows, so showing it again asks for
// nothing.
let previewed: string | null = null;

async function showPreview() {
  previewing.value = true;
  const sent = text.value;
  if (previewed === sent) return;
  if (sent === (props.ticket.body ?? "")) {
    preview.value = props.ticket.body_html; // what the page shows already
    previewed = sent;
    return;
  }
  preview.value = "";
  try {
    const res = await post("/api/preview", { body: sent });
    const ans = await res.json();
    if (text.value !== sent) return; // an answer for text since changed
    preview.value = res.ok ? ans.html : "";
    previewed = res.ok ? sent : null;
    if (!res.ok) notice.value = { kind: "error", text: `Couldn't preview the body: ${ans.error ?? res.status}.` };
  } catch {
    notice.value = { kind: "error", text: "Couldn't preview the body: can't reach the sprintdown server." };
  }
}

// shown is the preview's body, for its links to its parts.
let shown: HTMLElement | null = null;
function previewRendered(el: HTMLElement | null) {
  shown = el;
}
function openPart(name: string) {
  const part = shown && findPart(shown, name);
  if (part) showPart(part);
}

// A file attached while the preview shows goes in it at once.
watch(text, () => {
  if (previewing.value) void showPreview();
});

// same says whether two bodies read back the same from a ticket file.
const same = (a: string, b: string) => a.replace(/\r\n/g, "\n").replace(/^\n+|\n+$/g, "") === b.replace(/\r\n/g, "\n").replace(/^\n+|\n+$/g, "");

// stop ends the edit, with the focus back on the Edit body button, so the
// keyboard carries on from here and not from the top of the page.
const editButton = ref<HTMLButtonElement | null>(null);
async function stop() {
  editing.value = false;
  await nextTick();
  editButton.value?.focus();
}

function cancel() {
  void stop();
  notice.value = null;
  theirs.value = null;
  attach.clear();
}

async function save() {
  if (same(text.value, base)) {
    cancel(); // nothing to save
    return;
  }
  let files;
  try {
    files = await attach.sending();
  } catch (err) {
    notice.value = { kind: "error", text: `Couldn't save the body: ${(err as Error).message}.` };
    return;
  }
  busy.value = true;
  try {
    const { notice: n, answer } = await sendChange("/api/tickets/" + encodeURIComponent(props.ticket.id) + "/edit",
      { field: "body", from: base, to: text.value, ...(files.length ? { files } : {}) },
      { failed: "Couldn't save the body", done: "Saved the body" });
    notice.value = n;
    if (!n || n.kind === "warn") {
      attach.clear();
      void stop();
    } else if (answer?.ticket && (answer.ticket.body ?? "") !== base) {
      theirs.value = answer.ticket.body ?? ""; // no body is left out of the answer
      base = theirs.value;
    }
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <div class="body-editor">
    <template v-if="editing">
      <div class="body-tabs">
        <button type="button" :class="{ on: !previewing }" @click="previewing = false">Write</button>
        <button type="button" :class="{ on: previewing }" @click="showPreview">Preview</button>
        <button type="button" class="attach" :disabled="busy" title="Attach files: or paste them, or drop them on the body"
          @click="picker?.click()">Attach…</button>
        <input ref="picker" type="file" multiple hidden aria-label="Attach files" @change="attach.onPick">
      </div>
      <textarea v-if="!previewing" ref="area" v-model="text" aria-label="body" rows="14" :disabled="busy"
        @paste="attach.onPaste" @dragover="attach.onDragOver" @drop="attach.onDrop"></textarea>
      <MarkdownBody v-else class="preview" :html="preview" :local="newFiles" :page="ticketPath(ticket.id)"
        @open-part="openPart" @rendered="previewRendered" />
      <p v-if="problem" class="banner error">{{ problem }}</p>
      <Attachments :files="listed" :local="newFiles" title="New files" />
      <div v-if="theirs !== null" class="theirs">
        <p class="muted">The file's body now, which someone changed since you started. Saving again replaces it with yours.</p>
        <pre>{{ theirs }}</pre>
      </div>
      <p v-if="notice" :class="['banner', notice.kind]">{{ notice.text }}</p>
      <div class="body-actions">
        <button type="button" :disabled="busy" @click="save">{{ busy ? "Saving…" : "Save" }}</button>
        <button type="button" :disabled="busy" @click="cancel">Cancel</button>
      </div>
    </template>
    <template v-else>
      <button v-if="!locked" ref="editButton" type="button" class="edit" aria-label="Edit body" @click="start">Edit body</button>
      <slot />
      <p v-if="notice" :class="['banner', notice.kind]">{{ notice.text }}</p>
    </template>
  </div>
</template>
