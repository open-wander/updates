package updatecheck

// Event names. Wander and Ramble log them as the message's event so lines
// match across products.
const (
	// EventAvailable is logged at info level.
	EventAvailable = "update.available"
	// EventSecurity is logged at warn level.
	EventSecurity = "update.security"
)

// Field is one key and value of a log line.
type Field struct {
	Key, Value string
}

// KV flattens fields into the alternating key and value arguments hclog takes.
// Other loggers, such as log/slog, take the fields as key and value pairs in order.
func KV(fields []Field) []any {
	kv := make([]any, 0, 2*len(fields))
	for _, f := range fields {
		kv = append(kv, f.Key, f.Value)
	}
	return kv
}

// AvailableMessage gives the text and fields for EventAvailable. Every value
// comes from a validated field, so none can carry a newline into a log.
func AvailableMessage(r *Result) (string, []Field) {
	return "a newer version is available", []Field{
		{"running", r.Running},
		{"latest", r.Latest},
		{"release_notes_url", r.ReleaseNotesURL},
	}
}

// SecurityMessage gives the text and fields for EventSecurity.
func SecurityMessage(running string, n SecurityNotice) (string, []Field) {
	fixed := "none"
	msg := "a security advisory affects this version; no fixed release exists yet"
	if n.Fixed != nil {
		fixed = *n.Fixed
		msg = "a security advisory affects this version; fixed in " + fixed
	}
	return msg, []Field{
		{"running", running},
		{"id", n.ID},
		{"severity", n.Severity},
		{"fixed", fixed},
		{"url", n.URL},
	}
}
