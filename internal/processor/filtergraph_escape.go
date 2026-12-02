package processor

import "strings"

// filterGraphOptionValueEscaper backslash-escapes the characters that are
// special when a value is embedded in a filtergraph spec parsed by
// AVFilterGraphParsePtr. FFmpeg parses the string in two levels:
//   - Level 1 (avfilter_graph_parse_ptr / parse_filter) splits on ',', ';',
//     '[', ']' and strips one level of backslash and single-quote escaping.
//   - Level 2 (avfilter_init_str / av_opt_set_from_string) splits on ':' and
//     strips a second level of backslash and single-quote escaping.
//
// Characters consumed at Level 2 (backslash, single quote, and ':') therefore
// require two levels of escaping (for example, Windows drive paths like
// C:\Users\... become C\\:\\\\Users\\\\...), while Level-1-only delimiters
// (',', ';', '[', ']') require one level. NewReplacer scans left-to-right
// without reprocessing inserted backslashes, so there are no ordering hazards.
var filterGraphOptionValueEscaper = strings.NewReplacer(
	`\`, `\\\\`,
	`'`, `\\\'`,
	`:`, `\\:`,
	`,`, `\,`,
	`;`, `\;`,
	`[`, `\[`,
	`]`, `\]`,
)

// escapeFilterGraphOptionValue returns path escaped so it can be concatenated
// after stats_file= inside a comma-separated filtergraph spec without
// corrupting the parse.
func escapeFilterGraphOptionValue(path string) string {
	return filterGraphOptionValueEscaper.Replace(path)
}
