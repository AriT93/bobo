package export

import (
	"fmt"
	"strings"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

// Markdown renders the current view and appends its numbered link definitions.
func Markdown(res *reader.Result) string {
	var out strings.Builder
	for _, line := range res.MarkdownLines() {
		out.WriteString(line)
		out.WriteByte('\n')
	}
	first := true
	for _, link := range res.Links {
		if link.URL == "" {
			continue // interactive controls have no destination
		}
		if first && out.Len() != 0 {
			out.WriteByte('\n')
		}
		first = false
		destination := link.URL
		if strings.ContainsAny(destination, "()<> \t") {
			destination = "<" + strings.NewReplacer("<", "\\<", ">", "\\>").Replace(destination) + ">"
		}
		fmt.Fprintf(&out, "[%d]: %s\n", link.N, destination)
	}
	return out.String()
}
