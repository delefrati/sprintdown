<script setup lang="ts">
import { computed } from "vue";
import { RouterLink } from "vue-router";
import { dragging, onDragStart } from "../moves";
import { openMenu, selectClick, selected } from "../selection";
import { loadedBoard, pending, ticketIndex } from "../store";
import type { Ticket } from "../types";
import { heldText, isDone, localText, ticketPath, waitingOn } from "../tickets";
import Avatar from "./Avatar.vue";
import EpicPill from "./EpicPill.vue";

// list is the list the card shows in, for selecting a range of it. A read-only
// card, in a closed sprint, can only be opened.
const { ticket, list, readOnly = false } = defineProps<{ ticket: Ticket; list: Ticket[]; readOnly?: boolean }>();

const unknownStatus = computed(() => ticket.status !== "" && !loadedBoard.value.statuses.includes(ticket.status));
const waiting = computed(() =>
  isDone(loadedBoard.value, ticket.status) ? [] : waitingOn(loadedBoard.value, ticket.depends_on, (id) => ticketIndex.value.get(id)?.status));

// A ticket with no ID can't move, and one with a move in flight can't move
// again until it's answered. One the user's clone changed can't move either,
// but its card is draggable, so the drag can say why (see startDrag).
const moving = computed(() => pending.has(ticket.id));
const movable = computed(() => !!ticket.id && !moving.value && !readOnly);

const LOCAL_TITLE = "Changed in your clone, not pushed yet: it can't move until you push or discard the change";

// local says how the user's clone has the ticket, when that isn't pushed.
const local = computed(() => localText(ticket, loadedBoard.value.local?.remote));
const held = computed(() => heldText(ticket));

// A right-click anywhere on the card opens the menu, but on its ID it's the
// browser's, whose menu has the card's link.
function cardMenu(e: MouseEvent) {
  if (!readOnly && !(e.target as Element).closest(".card-id")) openMenu(e, ticket);
}
</script>

<template>
  <RouterLink class="card" :class="{ pending: moving, local: !!local, selected: selected.has(ticket.id) }" :to="ticketPath(ticket.id)"
    :draggable="movable ? 'true' : 'false'" :title="local ? LOCAL_TITLE : undefined"
    @click="readOnly || selectClick($event, ticket, list)" @contextmenu="cardMenu"
    @dragstart="readOnly ? $event.preventDefault() : onDragStart($event, ticket)" @dragend="dragging = null">
    <div class="card-id">{{ ticket.id || ticket.path }}{{ unknownStatus ? " · " + ticket.status : "" }}</div>
    <div class="card-title">{{ ticket.title || "(no title)" }}</div>
    <div class="card-meta">
      <Avatar :owner="ticket.owner" />
      <span v-if="ticket.points != null" class="pill">{{ ticket.points }} pts</span>
      <EpicPill v-if="ticket.epic" :label="ticket.epic" />
      <span v-if="waiting.length" class="pill wait">waits on {{ waiting.join(", ") }}</span>
      <span v-if="moving" class="pill moving">moving…</span>
    </div>
    <div v-if="local" class="card-local">Not pushed: {{ local }}<template v-if="held"> ({{ held }})</template></div>
  </RouterLink>
</template>
