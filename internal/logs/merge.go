package logs

import (
	"slices"
	"sort"
	"time"
)

// lineOverhead is what a line costs beside its text in the byte limits: the
// strings and fields around it.
const lineOverhead = 200

// limits bounds lines held in memory, by count and by bytes.
type limits struct{ lines, bytes int }

// held is a line waiting to be sent.
type held struct {
	ProjectLine
	// at orders the lines. It is the line's timestamp, but never below the
	// one before it of the same container, so sorting by it keeps each log in
	// its own order: the timestamps of stdout and stderr can be microseconds
	// out of order, and the rest of a split line has none.
	at time.Time
	// arrived is when Berth read the line.
	arrived time.Time
}

func (h *held) cost() int { return lineOverhead + len(h.Text) }

// merger puts the lines of several containers into the order of their
// timestamps and bounds how many wait.
type merger struct {
	lines []held
	bytes int
	// last is the newest at of each container, by its index.
	last map[int]time.Time
}

func newMerger() *merger { return &merger{last: make(map[int]time.Time)} }

func (m *merger) add(src int, l Line, at, now time.Time) {
	if last := m.last[src]; at.Before(last) {
		at = last
	}
	m.last[src] = at
	h := held{ProjectLine: ProjectLine{Line: l, Src: src}, at: at, arrived: now}
	m.lines = append(m.lines, h)
	m.bytes += h.cost()
}

func (m *merger) holds(src int) bool {
	return slices.ContainsFunc(m.lines, func(h held) bool { return h.Src == src })
}

// over reports whether more than n times lim is held.
func (m *merger) over(lim limits, n int) bool {
	return len(m.lines) > n*lim.lines || m.bytes > n*lim.bytes
}

// cut drops the oldest lines until lim holds and returns how many went and
// from which containers. The limit is shared: only containers that hold
// more than their part lose lines, so a chatty one cannot push out the lines
// of the others.
func (m *merger) cut(lim limits) (int, map[int]bool) {
	if !m.over(lim, 1) {
		return 0, nil
	}
	lines, bytes := make(map[int]int), make(map[int]int)
	for i := range m.lines {
		h := &m.lines[i]
		lines[h.Src]++
		bytes[h.Src] += h.cost()
	}
	maxLines, maxBytes := share(lines, lim.lines), share(bytes, lim.bytes)
	clear(lines)
	clear(bytes)
	from := make(map[int]bool)
	kept := make([]held, 0, min(len(m.lines), lim.lines))
	m.bytes = 0
	for i := len(m.lines) - 1; i >= 0; i-- {
		h := &m.lines[i]
		lines[h.Src]++
		bytes[h.Src] += h.cost()
		// Once a line is left out, so is everything before it: bytes only
		// grows, even past a line that would fit again.
		if lines[h.Src] > maxLines || bytes[h.Src] > maxBytes {
			from[h.Src] = true
			continue
		}
		kept = append(kept, *h)
		m.bytes += h.cost()
	}
	slices.Reverse(kept)
	dropped := len(m.lines) - len(kept)
	m.lines = kept
	return dropped, from
}

// share returns the most each container may hold so that all together stay
// within limit; what the small ones leave goes to the large ones.
func share(sizes map[int]int, limit int) int {
	sorted := make([]int, 0, len(sizes))
	for _, n := range sizes {
		sorted = append(sorted, n)
	}
	slices.Sort(sorted)
	for i, n := range sorted {
		part := limit / (len(sorted) - i)
		if n > part {
			return part
		}
		limit -= n
	}
	return slices.Max(append(sorted, 0))
}

// take removes and returns the lines ready to be sent, in order: those up to
// the newest timestamp that arrived by cutoff. A line that arrived later but
// is older still finds its place among them; the others wait for their turn.
func (m *merger) take(cutoff time.Time) []ProjectLine {
	var newest time.Time
	any := false
	for i := range m.lines {
		h := &m.lines[i]
		if !h.arrived.After(cutoff) {
			any = true
			if h.at.After(newest) {
				newest = h.at
			}
		}
	}
	if !any {
		return nil
	}
	return m.takeUntil(newest)
}

// takeUntil removes and returns the lines up to and with t, in order.
func (m *merger) takeUntil(t time.Time) []ProjectLine {
	slices.SortStableFunc(m.lines, func(a, b held) int { return a.at.Compare(b.at) })
	n := sort.Search(len(m.lines), func(i int) bool { return m.lines[i].at.After(t) })
	out := make([]ProjectLine, n)
	for i := range out {
		out[i] = m.lines[i].ProjectLine
		m.bytes -= m.lines[i].cost()
	}
	m.lines = append([]held(nil), m.lines[n:]...)
	return out
}
