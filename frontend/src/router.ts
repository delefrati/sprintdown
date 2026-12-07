import { createRouter, createWebHashHistory, type RouterHistory } from "vue-router";
import "./pages"; // the routes' meta.nav type
import { navIcons } from "./navIcons";
import BoardView from "./views/BoardView.vue";
import ListView from "./views/ListView.vue";
import TicketView from "./views/TicketView.vue";
import FilePage from "./views/FilePage.vue";
import ChartsView from "./views/ChartsView.vue";
import ReportView from "./views/ReportView.vue";
import EpicsView from "./views/EpicsView.vue";
import NewTicketView from "./views/NewTicketView.vue";
import SettingsView from "./views/SettingsView.vue";

// Routes live in the URL's hash, so the server only serves one page:
// #/board/<sprint>, #/list?<filters>, #/ticket/<ID>?tab=history, #/ticket/<ID>#<part>
// for a part of its body (see parts.ts), #/charts/<sprint>,
// #/reports/sprint/<sprint>, #/reports/epic/<epic>, #/new, #/settings, and
// #/file/files/<hash>/<name> for a file kept with a ticket. A route with
// meta.nav has a link in the navigation (see pages.ts).
export function createAppRouter(history: RouterHistory = createWebHashHistory()) {
  return createRouter({
    history,
    routes: [
      {
        path: "/board/:sprint?", name: "board", component: BoardView, alias: "/",
        meta: { nav: { label: "Board", to: "/board", order: 10, icon: navIcons.board } },
      },
      { path: "/list", name: "list", component: ListView, meta: { nav: { label: "List", order: 20, icon: navIcons.list } } },
      // An old link to the Backlog page keeps its filters. It opened on the
      // backlog, and its sprint filter is now the scope.
      {
        path: "/backlog",
        redirect: (to) => {
          const { sprint, ...rest } = to.query;
          return { path: "/list", query: { ...rest, scope: sprint ?? "backlog" } };
        },
      },
      {
        path: "/charts/:sprint?", name: "charts", component: ChartsView,
        meta: { nav: { label: "Charts", to: "/charts", order: 30, icon: navIcons.charts } },
      },
      {
        path: "/reports/sprint/:sprint?", name: "sprint-report", component: ReportView,
        meta: { nav: { label: "Sprint report", to: "/reports/sprint", order: 40, icon: navIcons.sprintReport } },
      },
      {
        path: "/reports/epic/:epic?", name: "epic-report", component: EpicsView,
        meta: { nav: { label: "Epic report", to: "/reports/epic", order: 50, icon: navIcons.epicReport } },
      },
      { path: "/ticket/:id", name: "ticket", component: TicketView },
      { path: "/file/:path(.*)", name: "file", component: FilePage },
      { path: "/new", name: "new", component: NewTicketView, meta: { nav: { label: "New ticket", order: 60, icon: navIcons.newTicket } } },
      { path: "/settings", name: "settings", component: SettingsView, meta: { nav: { label: "Settings", order: 65, icon: navIcons.settings } } },
      // Anything else shows the current sprint's board.
      { path: "/:rest(.*)*", component: BoardView },
    ],
    // A new page starts at the top. Changing the backlog's filters doesn't.
    scrollBehavior: (to, from) => (to.path === from.path ? false : { top: 0 }),
  });
}
