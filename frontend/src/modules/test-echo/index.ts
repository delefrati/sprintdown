// The test-echo module's page code, for sprintdown's own tests and the
// smallest example of a module's page (see the design's modules.md): a page
// that echoes a ticket's title from the module's own route, and a button on
// the ticket page that opens it for that ticket.
import type { PageModule } from "../../moduleHost";
import EchoPage from "./EchoPage.vue";
import { echo } from "./echo";

const testEcho: PageModule = {
  name: "test-echo",
  setup(ctx) {
    ctx.addPage({ path: "", component: EchoPage, nav: { label: "Echo" } });
    ctx.addTicketAction({
      label: "Echo the title",
      run: (ticket) => echo(ctx, ticket.id),
    });
  },
};
export default testEcho;
