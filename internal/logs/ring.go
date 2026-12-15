package logs

// Ring keeps the last lines of a log up to a fixed capacity, dropping the
// oldest. It is not safe for concurrent use.
type Ring struct {
	lines []Line
	start int // index of the oldest line
	n     int
}

// NewRing returns an empty Ring that holds at most capacity lines. A Ring
// with capacity below one holds nothing.
func NewRing(capacity int) *Ring {
	return &Ring{lines: make([]Line, max(capacity, 0))}
}

// Add appends lines, dropping the oldest ones beyond capacity.
func (r *Ring) Add(lines ...Line) {
	c := len(r.lines)
	if c == 0 {
		return
	}
	if len(lines) > c {
		lines = lines[len(lines)-c:]
	}
	for _, l := range lines {
		if r.n < c {
			r.lines[(r.start+r.n)%c] = l
			r.n++
			continue
		}
		r.lines[r.start] = l
		r.start = (r.start + 1) % c
	}
}

// Last returns up to n of the newest lines, oldest first; all of them when n
// is zero or below. The slice is a copy.
func (r *Ring) Last(n int) []Line {
	if n <= 0 || n > r.n {
		n = r.n
	}
	out := make([]Line, n)
	c := len(r.lines)
	first := r.start + r.n - n
	for i := range out {
		out[i] = r.lines[(first+i)%c]
	}
	return out
}

// Len returns the number of lines held.
func (r *Ring) Len() int {
	return r.n
}
