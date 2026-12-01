package main

import "sort"

func sortNotesAsc(n []Note) {
	// Misskey の ID は時系列でソート可能（aid 等は長さが揃っている）。
	sort.Slice(n, func(i, j int) bool { return n[i].ID < n[j].ID })
}
