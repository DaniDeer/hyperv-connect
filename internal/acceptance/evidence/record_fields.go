package evidence

// FieldCount returns the number of fields in the record.
//
// Fields containing null values are included in the count.
// The zero-value record contains no fields.
func (r Record) FieldCount() int {
	return len(r.fields)
}
