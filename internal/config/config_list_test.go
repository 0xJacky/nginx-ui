package config

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"time"
)

func TestSortByIndex(t *testing.T) {
	configs := func() []Config {
		return []Config{{Name: "b", Index: 24}, {Name: "c", Index: 3}, {Name: "a", Index: 27}, {Name: "d", Index: 11}}
	}
	for _, tc := range []struct {
		order string
		want  []uint64
	}{
		{"desc", []uint64{27, 24, 11, 3}},
		{"asc", []uint64{3, 11, 24, 27}},
	} {
		sorted := Sort("index", tc.order, configs())
		for i, c := range sorted {
			if c.Index != tc.want[i] {
				t.Fatalf("Sort(index, %s) = %v, want %v", tc.order, indexes(sorted), tc.want)
			}
		}
	}
}

func indexes(configs []Config) []uint64 {
	out := make([]uint64, len(configs))
	for i, c := range configs {
		out[i] = c.Index
	}
	return out
}

// TestSortListsEqualEntriesByName sorts by every key the site, stream and
// config lists offer, with few different values, from several input orders.
func TestSortListsEqualEntriesByName(t *testing.T) {
	const count = 40 // more than the 12 entries sort handles by insertion
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	statuses := []Status{StatusDisabled, StatusEnabled, StatusMaintenance}

	input := make([]Config, count)
	for i := range input {
		input[i] = Config{
			Name:        fmt.Sprintf("c%02d", i),
			ModifiedAt:  base.Add(time.Duration(i%3) * time.Hour),
			Status:      statuses[i%3],
			NamespaceID: uint64(i % 3),
			Index:       uint64(i % 3),
			IsDir:       i%4 == 0,
		}
	}

	// names lists the entries of one kind, group by group.
	names := func(isDir bool, groups ...int) (out []string) {
		for _, group := range groups {
			for i, c := range input {
				if c.IsDir == isDir && (group < 0 || i%3 == group) {
					out = append(out, c.Name)
				}
			}
		}
		return
	}

	for _, key := range []string{"modified_at", "status", "namespace_id", "index", "", "unknown"} {
		up, down := []int{0, 1, 2}, []int{2, 1, 0}
		if key == "" || key == "unknown" {
			up, down = []int{-1}, []int{-1}
		}
		want := map[string][]string{
			"asc":  append(names(true, up...), names(false, up...)...),
			"desc": append(names(false, down...), names(true, down...)...),
		}
		for order := range want {
			for seed := range int64(5) {
				shuffled := slices.Clone(input)
				rand.New(rand.NewSource(seed)).Shuffle(count, func(i, j int) {
					shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
				})
				got := make([]string, 0, count)
				for _, c := range Sort(key, order, shuffled) {
					got = append(got, c.Name)
				}
				if !slices.Equal(got, want[order]) {
					t.Fatalf("Sort(%q, %s) = %v, want %v", key, order, got, want[order])
				}
			}
		}
	}
}
