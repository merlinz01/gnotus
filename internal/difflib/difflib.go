// Package difflib finds the differences between sequences of strings,
// like Python's difflib.SequenceMatcher without junk heuristics.
package difflib

// Opcode describes how to turn a[I1:I2] into b[J1:J2].
// Tag is "equal", "replace", "delete" or "insert".
type Opcode struct {
	Tag            string
	I1, I2, J1, J2 int
}

type match struct{ a, b, size int }

// Opcodes gets the operations that turn a into b.
func Opcodes(a, b []string) []Opcode {
	b2j := map[string][]int{}
	for j, s := range b {
		b2j[s] = append(b2j[s], j)
	}
	blocks := matchingBlocks(a, b, b2j)
	var codes []Opcode
	i, j := 0, 0
	for _, m := range blocks {
		tag := ""
		switch {
		case i < m.a && j < m.b:
			tag = "replace"
		case i < m.a:
			tag = "delete"
		case j < m.b:
			tag = "insert"
		}
		if tag != "" {
			codes = append(codes, Opcode{tag, i, m.a, j, m.b})
		}
		i, j = m.a+m.size, m.b+m.size
		if m.size > 0 {
			codes = append(codes, Opcode{"equal", m.a, i, m.b, j})
		}
	}
	return codes
}

// longestMatch finds the longest matching block in a[alo:ahi] and b[blo:bhi],
// the earliest in a and then in b if there are several. b2j maps each string
// in b to its indexes.
func longestMatch(a []string, b2j map[string][]int, alo, ahi, blo, bhi int) match {
	besti, bestj, bestsize := alo, blo, 0
	j2len := map[int]int{}
	for i := alo; i < ahi; i++ {
		newj2len := map[int]int{}
		for _, j := range b2j[a[i]] {
			if j < blo {
				continue
			}
			if j >= bhi {
				break
			}
			k := j2len[j-1] + 1
			newj2len[j] = k
			if k > bestsize {
				besti, bestj, bestsize = i-k+1, j-k+1, k
			}
		}
		j2len = newj2len
	}
	return match{besti, bestj, bestsize}
}

func matchingBlocks(a, b []string, b2j map[string][]int) []match {
	type span struct{ alo, ahi, blo, bhi int }
	queue := []span{{0, len(a), 0, len(b)}}
	var found []match
	for len(queue) > 0 {
		s := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		m := longestMatch(a, b2j, s.alo, s.ahi, s.blo, s.bhi)
		if m.size == 0 {
			continue
		}
		found = append(found, m)
		if s.alo < m.a && s.blo < m.b {
			queue = append(queue, span{s.alo, m.a, s.blo, m.b})
		}
		if m.a+m.size < s.ahi && m.b+m.size < s.bhi {
			queue = append(queue, span{m.a + m.size, s.ahi, m.b + m.size, s.bhi})
		}
	}
	sortMatches(found)
	// Join adjacent blocks
	var blocks []match
	i1, j1, k1 := 0, 0, 0
	for _, m := range found {
		if i1+k1 == m.a && j1+k1 == m.b {
			k1 += m.size
			continue
		}
		if k1 > 0 {
			blocks = append(blocks, match{i1, j1, k1})
		}
		i1, j1, k1 = m.a, m.b, m.size
	}
	if k1 > 0 {
		blocks = append(blocks, match{i1, j1, k1})
	}
	return append(blocks, match{len(a), len(b), 0})
}

func sortMatches(ms []match) {
	// Insertion sort: the blocks are few and mostly in order
	for i := 1; i < len(ms); i++ {
		for j := i; j > 0 && (ms[j].a < ms[j-1].a || (ms[j].a == ms[j-1].a && ms[j].b < ms[j-1].b)); j-- {
			ms[j], ms[j-1] = ms[j-1], ms[j]
		}
	}
}
