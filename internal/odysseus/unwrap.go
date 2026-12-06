package odysseus

import (
	"fmt"
	"regexp"
	"strings"
)

const shellWord = `(?:"[^"]*"|'[^']*'|[^\s;&|]+)`

var (
	// export K=V && / export K=V ; chained on one line
	reExportChain = regexp.MustCompile(`^export\s+([A-Za-z_][A-Za-z0-9_]*=` + shellWord + `)\s*(?:&&|;)\s*`)
	// venv or conda activation, or a cd, before the server. Argos runs
	// llama-server from its own image, so these are dropped.
	reSetup = regexp.MustCompile(`^(?:(?:source|\.)\s+` + shellWord +
		`|eval\s+"\$\(conda shell\.bash hook\)"\s*&&\s*conda\s+activate\s+` + shellWord +
		`|conda\s+activate\s+` + shellWord +
		`|cd\s+` + shellWord + `)\s*&&\s*`)
	// Odysseus' GGUF prelude (static/js/cookbook.js):
	//   MODEL_FILE=<path> && { [ -n "$MODEL_FILE" ] && [ -f "$MODEL_FILE" ]; } || { echo ...; exit 1; } && <serve>
	reModelFile = regexp.MustCompile(`^MODEL_FILE=(\$\([^\n]*?\)|"[^"]*"|'[^']*'|[^\s;&|]+)\s*&&\s*\{[^{}]*\}\s*\|\|\s*\{[^{}]*\}\s*&&\s*`)
	// `llama-server ... || python3 -m llama_cpp.server ...`: Odysseus' fallback
	// for hosts without llama-server. Argos always has it.
	reFallback   = regexp.MustCompile(`\s+\|\|\s+(?:python3?\s+-m\s+llama_cpp\.server|\S*llama-server)\b[\s\S]*$`)
	reHomeQuoted = regexp.MustCompile(`\$\{?HOME\}?'([^']*)'`)
)

// unwrapShell turns the shell around an Odysseus serve command into the plain
// form ParseCommand reads: setup before the server is dropped, chained
// exports get their own lines, the MODEL_FILE prelude's path goes where
// "$MODEL_FILE" was, and the llama-cpp-python fallback after || is dropped.
func unwrapShell(cmd string) (string, error) {
	text := strings.TrimSpace(reCont.ReplaceAllString(cmd, " "))
	var lines []string
	modelFile := ""
	for {
		// own-line exports and comments stay as they are
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			first := strings.TrimSpace(text[:i])
			if strings.HasPrefix(first, "#") || first == "" ||
				(reExport.MatchString(first) && !strings.Contains(first, "&&") && !strings.Contains(first, ";")) {
				if first != "" {
					lines = append(lines, first)
				}
				text = strings.TrimSpace(text[i+1:])
				continue
			}
		}
		if m := reExportChain.FindStringSubmatchIndex(text); m != nil {
			lines = append(lines, "export "+text[m[2]:m[3]])
			text = strings.TrimSpace(text[m[1]:])
			continue
		}
		if m := reSetup.FindStringIndex(text); m != nil {
			text = strings.TrimSpace(text[m[1]:])
			continue
		}
		if m := reModelFile.FindStringSubmatchIndex(text); m != nil {
			modelFile = text[m[2]:m[3]]
			text = strings.TrimSpace(text[m[1]:])
			continue
		}
		break
	}
	if modelFile != "" {
		v := modelFile
		if len(v) >= 2 && v[0] == v[len(v)-1] && (v[0] == '"' || v[0] == '\'') {
			v = v[1 : len(v)-1]
		}
		if strings.HasPrefix(v, "$(") && !rePrintf.MatchString(v) {
			return "", fmt.Errorf("the preset looks for its .gguf when it starts ($(find ...)); save it in Odysseus with a model file picked")
		}
		q := `"` + v + `"`
		text = strings.NewReplacer(`"$MODEL_FILE"`, q, `"${MODEL_FILE}"`, q, `${MODEL_FILE}`, q, `$MODEL_FILE`, q).Replace(text)
	}
	text = reFallback.ReplaceAllString(text, "")
	text = rePrintf.ReplaceAllStringFunc(text, func(s string) string {
		m := rePrintf.FindStringSubmatch(s)
		if m[1] != "" {
			return m[1]
		}
		return m[2]
	})
	text = reHomeQuoted.ReplaceAllString(text, "$${HOME}$1")
	return strings.Join(append(lines, text), "\n"), nil
}
