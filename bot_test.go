package main

import (
	"strings"
	"testing"
)

func TestRejectionListsAllReasons(t *testing.T) {
	got := rejection([]string{"書式A", "書式B"}, []string{"登録済み"})
	for _, want := range []string{"・書式A", "・書式B", "・登録済み", "申請のしかた"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q を含むはず: %s", want, got)
		}
	}
	if strings.Contains(rejection(nil, []string{"登録済み"}), "申請のしかた") {
		t.Error("書式の不備がなければガイダンス本文は付けない")
	}
}
