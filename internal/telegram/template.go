package telegram

import "strings"

// Render substitutes {placeholder} tokens in a message template with the given
// values. Keys are named without braces; Render adds them. A key with no value
// is left as its literal "{key}" rather than blanked, so a template that names
// something the event did not supply is visible in the message instead of
// silently losing a word.
//
// The template is rendered at send time, not when the message is queued, so an
// edit to the template applies to messages already waiting.
func Render(tmpl string, vars map[string]string) string {
	if tmpl == "" {
		tmpl = "{event}: {detail}"
	}
	if len(vars) == 0 {
		return tmpl
	}
	pairs := make([]string, 0, len(vars)*2)
	for key, value := range vars {
		pairs = append(pairs, "{"+key+"}", value)
	}
	return strings.NewReplacer(pairs...).Replace(tmpl)
}