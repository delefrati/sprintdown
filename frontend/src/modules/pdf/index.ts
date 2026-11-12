// The pdf module's page code (see the design's modules.md): a button on the
// ticket page that downloads the ticket as a PDF made on the server, set in
// fonts the PDF embeds, and one on the sprint and epic reports that downloads
// their tickets in one PDF. For one ticket, the page's own "Print or save as PDF"
// does the same in the browser; the module is for PDFs made without one, such
// as from "sprintdown pdf".
import type { PageModule } from "../../moduleHost";
import { download } from "./download";

const pdf: PageModule = {
  name: "pdf",
  setup(ctx) {
    ctx.addTicketAction({
      label: "Download PDF",
      run: (ticket) => download(ctx, "ticket/" + encodeURIComponent(ticket.id), ticket.id + ".pdf"),
    });
    ctx.addReportAction({
      label: "Download PDF",
      run: (report) =>
        report.kind === "sprint"
          ? download(ctx, "sprint/" + encodeURIComponent(report.sprint), "sprint-" + report.sprint + ".pdf")
          : download(ctx, "epic/" + encodeURIComponent(report.epic), "epic.pdf"),
    });
  },
};
export default pdf;
