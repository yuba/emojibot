package main

import "strings"

type ReactionKind int

const (
	ReactionOther ReactionKind = iota
	ReactionApprove
	ReactionVeto
)

// normalizeReaction は異体字セレクタ・ZWJ・性別記号・肌色修飾子を取り除く。
func normalizeReaction(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == 0xFE0F, r == 0xFE0E, r == 0x200D, r == 0x2640, r == 0x2642:
		case r >= 0x1F3FB && r <= 0x1F3FF:
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ClassifyReaction は 👍 ❤ ♥（承認）と 🙅（拒否）を判別する。
func ClassifyReaction(t string) ReactionKind {
	switch normalizeReaction(t) {
	case "👍", "❤", "♥":
		return ReactionApprove
	case "🙅":
		return ReactionVeto
	}
	return ReactionOther
}
