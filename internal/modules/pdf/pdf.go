// Package pdf is the pdf module (see the design's modules.md): PDFs of
// tickets made on the server, for what the browser's "Print or save as PDF"
// can't do: a PDF made without a browser, such as one an agent makes from the
// command line, and a sprint's or an epic's tickets in one file. Its routes
// are under /api/mod/pdf/, and its command is "sprintdown pdf".
//
// Each ticket starts a page, with its ID, title and fields, then its body's
// markdown laid out. The text is in fonts embedded in the PDF, in any script
// they cover: Latin, Greek, Cyrillic, Korean, Chinese and Japanese (see
// fonts.go).
package pdf

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"sprintdown/internal/module"
	"sprintdown/internal/tickets"
)

// Name is the module's name.
const Name = "pdf"

func init() {
	module.Register(module.Module{Name: Name, Routes: routes, Command: &module.Command{
		Args:  "[ID...]",
		About: commandAbout,
		New:   command,
	}})
}

// notFound is an error for something the board doesn't have.
type notFound struct{ what string }

func (e notFound) Error() string { return "no " + e.what }

// file is a PDF and the name to save it as.
type file struct {
	name string
	data []byte
}

// ticketsPDF is one PDF of the tickets the IDs name, in that order.
func ticketsPDF(r module.Reader, ids []string) (file, error) {
	var list []tickets.Ticket
	for _, id := range ids {
		t, ok := r.Ticket(id)
		if !ok {
			return file{}, notFound{"ticket " + id}
		}
		list = append(list, t)
	}
	title := list[0].ID + " " + list[0].Title
	name := list[0].ID + ".pdf"
	if len(list) > 1 {
		title = strings.Join(ids, ", ")
		name = list[0].ID + "-and-" + strconv.Itoa(len(list)-1) + "-more.pdf"
	}
	data, err := render(r.Board().Name, title, nil, list)
	return file{name, data}, err
}

// sprintPDF is a sprint's tickets in one PDF, after a page that says what
// the sprint is and lists them. Epic tickets aren't work in a sprint, so
// they're left out, as the board leaves them out.
func sprintPDF(r module.Reader, number string) (file, error) {
	b := r.Board()
	n, err := strconv.Atoi(number)
	i := slices.IndexFunc(b.Sprints, func(s tickets.Sprint) bool { return s.Number == n })
	if err != nil || i < 0 {
		return file{}, notFound{"sprint " + number}
	}
	s := b.Sprints[i]
	list := listed(r, b, func(t tickets.Ticket) bool { return t.Sprint == strconv.Itoa(n) && !t.IsEpic() })
	title := "Sprint " + strconv.Itoa(n)
	var about []string
	if !s.Start.IsZero() && !s.End.IsZero() {
		about = append(about, s.Start.Format("2006-01-02")+" to "+s.End.Format("2006-01-02"))
	}
	if s.State != "" {
		about = append(about, s.State)
	}
	c := &cover{title: title, goal: s.Goal, about: strings.Join(about, ", ")}
	data, err := render(b.Name, title, c, list)
	return file{"sprint-" + strconv.Itoa(n) + ".pdf", data}, err
}

// epicPDF is an epic's tickets in one PDF: the epic ticket first, when
// there is one, then the tickets that carry its label, after a page that
// lists them.
func epicPDF(r module.Reader, label string) (file, error) {
	b := r.Board()
	var list []tickets.Ticket
	for _, t := range b.Tickets {
		if t.IsEpic() && t.Title == label {
			if full, ok := r.Ticket(t.ID); ok {
				list = append(list, full)
			}
			break
		}
	}
	list = append(list, listed(r, b, func(t tickets.Ticket) bool { return t.Epic == label && !t.IsEpic() })...)
	if len(list) == 0 {
		return file{}, notFound{"epic " + label}
	}
	c := &cover{title: "Epic " + label}
	data, err := render(b.Name, c.title, c, list)
	return file{"epic-" + fileName(label) + ".pdf", data}, err
}

// listed is the board's tickets that keep says to, with their bodies, in the
// board's order: by rank, then by ID.
func listed(r module.Reader, b module.Board, keep func(tickets.Ticket) bool) []tickets.Ticket {
	var list []tickets.Ticket
	for _, t := range b.Tickets {
		if !keep(t) {
			continue
		}
		if full, ok := r.Ticket(t.ID); ok {
			t = full
		}
		list = append(list, t)
	}
	slices.SortStableFunc(list, func(a, b tickets.Ticket) int { return tickets.CompareRank(&a, &b) })
	return list
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// fileName is s made safe for a file's name.
func fileName(s string) string {
	return cmp.Or(strings.Trim(unsafeName.ReplaceAllString(s, "-"), "-."), "epic")
}

// cover is the first page of a PDF of several tickets.
type cover struct {
	title, goal, about string
}

// render lays out the tickets, after the cover if there is one, with the
// board's name in each page's footer.
func render(board, title string, c *cover, list []tickets.Ticket) ([]byte, error) {
	d, err := newDoc(title, board+" · "+title)
	if err != nil {
		return nil, err
	}
	if c != nil {
		if err := d.cover(c, list); err != nil {
			return nil, err
		}
	}
	for _, t := range list {
		if err := d.ticket(t); err != nil {
			return nil, err
		}
	}
	return d.bytes()
}

// cover lays out the first page: what the PDF is, and the tickets in it,
// each with its status and points.
func (d *doc) cover(c *cover, list []tickets.Ticket) error {
	if err := d.newPage(); err != nil {
		return err
	}
	if err := d.text([]span{{c.title, style{bold: true, size: 22, color: black}}}, margin, contentW, false); err != nil {
		return err
	}
	if c.about != "" {
		if err := d.text([]span{{c.about, style{size: bodySize, color: grey}}}, margin, contentW, false); err != nil {
			return err
		}
	}
	if c.goal != "" {
		d.y += 6
		if err := d.text([]span{{c.goal, style{size: 12, color: black}}}, margin, contentW, false); err != nil {
			return err
		}
	}
	d.y += 10
	points := 0.0
	for _, t := range list {
		if t.Points != nil {
			points += *t.Points
		}
	}
	count := strconv.Itoa(len(list)) + " tickets"
	if len(list) == 1 {
		count = "1 ticket"
	}
	if points > 0 {
		count += ", " + strconv.FormatFloat(points, 'f', -1, 64) + " points"
	}
	if err := d.text([]span{{count, style{bold: true, size: bodySize, color: black}}}, margin, contentW, false); err != nil {
		return err
	}
	if err := d.hrule(margin, contentW); err != nil {
		return err
	}
	for _, t := range list {
		meta := t.Status
		if t.Points != nil {
			meta += ", " + strconv.FormatFloat(*t.Points, 'f', -1, 64) + " pt"
		}
		row := []span{
			{t.ID + "  ", style{bold: true, size: bodySize, color: grey, keep: true}},
			{t.Title, style{size: bodySize, color: black}},
			{"  " + meta, style{size: 9, color: grey, keep: true}},
		}
		if err := d.text(row, margin, contentW, false); err != nil {
			return err
		}
		d.y += 2
	}
	return nil
}

// routes serves the PDFs: GET /ticket/{id}, /sprint/{number} and
// /epic/{label}.
func routes(h module.Host, mux *http.ServeMux) {
	serve := func(make func(r *http.Request) (file, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			f, err := make(r)
			var nf notFound
			switch {
			case errors.As(err, &nf):
				answerError(w, http.StatusNotFound, err)
			case err != nil:
				answerError(w, http.StatusInternalServerError, fmt.Errorf("can't make the PDF: %w", err))
			default:
				w.Header().Set("Content-Type", "application/pdf")
				w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.name}))
				w.Header().Set("Content-Length", strconv.Itoa(len(f.data)))
				_, _ = w.Write(f.data)
			}
		}
	}
	mux.HandleFunc("GET /ticket/{id}", serve(func(r *http.Request) (file, error) {
		return ticketsPDF(h, []string{r.PathValue("id")})
	}))
	mux.HandleFunc("GET /sprint/{number}", serve(func(r *http.Request) (file, error) {
		return sprintPDF(h, r.PathValue("number"))
	}))
	mux.HandleFunc("GET /epic/{label}", serve(func(r *http.Request) (file, error) {
		return epicPDF(h, r.PathValue("label"))
	}))
}

// answerError writes err as the JSON the other routes answer with.
func answerError(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

const commandAbout = `make a PDF of tickets, a sprint or an epic, without serve

With IDs, one PDF of those tickets. With --sprint or --epic, one of that
sprint's or epic's tickets, after a page that lists them. It reads the
tickets repo's files as they are, committed or not, and writes the PDF to
the file -o names, or else to the ticket's ID, sprint-<number> or
epic-<label>, with .pdf, in the current folder. -o - writes it to stdout.`

// command is "sprintdown pdf".
func command(fs *flag.FlagSet) module.Run {
	sprint := fs.String("sprint", "", "make a PDF of this sprint's tickets, by its number")
	epic := fs.String("epic", "", "make a PDF of this epic's tickets, by its label")
	out := fs.String("o", "", "the file to write, or - for stdout")
	return func(r module.Reader, args []string, stdout, stderr io.Writer) int {
		asked := 0
		for _, set := range []bool{len(args) > 0, *sprint != "", *epic != ""} {
			if set {
				asked++
			}
		}
		if asked != 1 {
			fmt.Fprintln(stderr, "pdf: name tickets, or one --sprint or --epic")
			return 2
		}
		var f file
		var err error
		switch {
		case *sprint != "":
			f, err = sprintPDF(r, *sprint)
		case *epic != "":
			f, err = epicPDF(r, *epic)
		default:
			f, err = ticketsPDF(r, args)
		}
		if err != nil {
			fmt.Fprintf(stderr, "pdf: %v\n", err)
			return 1
		}
		if *out == "-" {
			if _, err := stdout.Write(f.data); err != nil {
				fmt.Fprintf(stderr, "pdf: %v\n", err)
				return 1
			}
			return 0
		}
		path := cmp.Or(*out, f.name)
		if err := os.WriteFile(path, f.data, 0o644); err != nil {
			fmt.Fprintf(stderr, "pdf: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "wrote %s\n", path)
		return 0
	}
}
