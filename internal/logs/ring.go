package logs

// Ring keeps the last lines of a log up to a fixed capacity, dropping the
// oldest. It is not safe for concurrent use.
type Ring struct {
	capacity int
}

// NewRing returns an empty Ring that holds at most capacity lines.
func NewRing(capacity int) *Ring {
	return &Ring{capacity: capacity}
}

// Add appends lines, dropping the oldest ones beyond capacity.
func (r *Ring) Add(lines ...Line) {
}

// Last returns up to n of the newest lines, oldest first.
func (r *Ring) Last(n int) []Line {
	return nil
}

// Len returns the number of lines held.
func (r *Ring) Len() int {
	return 0
}
