package main

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// Blocks of the v1 surface. Every item belongs to one.
const (
	// blockIdentifiers holds the exported identifiers of the hand-written packages.
	blockIdentifiers = "a"
	// blockOperations holds the operations of the generated client that only it sends.
	blockOperations = "b"
	// blockModels holds the types of pkg/models.
	blockModels = "c"
)

// item is one line of the v1 surface: an identifier, an operation or a models type.
type item struct {
	// block is blockIdentifiers, blockOperations or blockModels.
	block string
	// id names the item, such as api.Users.Create, and is what MIGRATION.md refers to.
	id string
	// details is the rest of the line: the kind of an identifier or type, or the route of an
	// operation and whether the spec has it.
	details string
}

// checkItems fails when two items have the same id, or when a block has no item: a surface
// without one of its blocks was not read completely.
func checkItems(items []item) error {
	blocks := map[string]bool{}
	seen := map[string]bool{}
	for _, it := range items {
		if seen[it.id] {
			return fmt.Errorf("the v1 surface lists %s twice", it.id)
		}
		seen[it.id] = true
		blocks[it.block] = true
	}
	for _, block := range []string{blockIdentifiers, blockOperations, blockModels} {
		if !blocks[block] {
			return fmt.Errorf("block %s of the v1 surface is empty", block)
		}
	}
	return nil
}

// itemLine matches a line of the v1 surface file: a block, an id of two or more dotted Go
// identifiers, and the details.
var itemLine = regexp.MustCompile(`^([abc]) (` + goIdent + `(?:\.` + goIdent + `)+) (\S.*)$`)

// goIdent matches a Go identifier of ASCII letters, digits and underscores.
const goIdent = `[A-Za-z_][A-Za-z0-9_]*`

// readSurface parses a v1 surface file. It fails on a line that is not a comment, blank or an
// item, on items out of order or listed twice, and when a block is empty.
func readSurface(r io.Reader) ([]item, error) {
	var items []item
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := itemLine.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("line %d is not <block> <id> <details>: %q", n, line)
		}
		it := item{block: m[1], id: m[2], details: m[3]}
		if len(items) > 0 {
			last := items[len(items)-1]
			if cmp.Or(strings.Compare(last.block, it.block), strings.Compare(last.id, it.id)) >= 0 {
				return nil, fmt.Errorf("line %d, %s, is not after %s: the lines must be sorted "+
					"by block, then id, each once", n, it.id, last.id)
			}
		}
		items = append(items, it)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if err := checkItems(items); err != nil {
		return nil, err
	}
	return items, nil
}

// blockCounts returns the number of items in each block.
func blockCounts(items []item) map[string]int {
	counts := map[string]int{}
	for _, it := range items {
		counts[it.block]++
	}
	return counts
}
