// sprintdown's page. Templates are compiled at build time and nothing is put
// in innerHTML except the ticket body, which the server renders from markdown
// with raw HTML left out.
import "./token"; // takes the token out of the URL before the router reads it
import { createApp } from "vue";
import App from "./App.vue";
import { createAppRouter } from "./router";
import { setupModules } from "./moduleHost";
import { startPolling } from "./store";
import "./style.css";

const router = createAppRouter();
setupModules(router); // before the router reads the URL, which may be a module's page
createApp(App).use(router).mount("#app");
startPolling();
