package evidence

// Objects returns the named array as structured records.
//
// Missing fields, non-array values, and arrays containing
// non-object elements are rejected without partial results.
// Empty object arrays are valid.
func (r Record) Objects(name string) ([]Record, bool) {
	values, ok := r.fields[name].([]any)
	if !ok {
		return nil, false
	}

	records := make([]Record, len(values))

	for i, value := range values {
		fields, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}

		records[i] = Record{fields: fields}
	}

	return records, true
}
