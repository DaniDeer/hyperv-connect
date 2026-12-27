package evidence

// Has reports whether a field exists, including fields whose value is null.
func (r Record) Has(name string) bool {
	_, exists := r.fields[name]
	return exists
}
