import { createRouter, createWebHashHistory, type RouterHistory } from "vue-router";
import BoardView from "./views/BoardView.vue";
import BacklogView from "./views/BacklogView.vue";
import TicketView from "./views/TicketView.vue";

// Routes live in the URL's hash, so the server only serves one page:
// #/board/<sprint>, #/backlog?<filters>, #/ticket/<ID>.
export function createAppRouter(history: RouterHistory = createWebHashHistory()) {
  return createRouter({
    history,
    routes: [
      { path: "/board/:sprint?", name: "board", component: BoardView, alias: "/" },
      { path: "/backlog", name: "backlog", component: BacklogView },
      { path: "/ticket/:id", name: "ticket", component: TicketView },
      // Anything else shows the current sprint's board.
      { path: "/:rest(.*)*", component: BoardView },
    ],
    // A new page starts at the top. Changing the backlog's filters doesn't.
    scrollBehavior: (to, from) => (to.path === from.path ? false : { top: 0 }),
  });
}
