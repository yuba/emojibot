package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSafeClientRefusesInternalAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	if _, err := newSafeClient().Get(srv.URL); err == nil {
		t.Fatal("ループバックへ接続できてしまった")
	}
}

func TestFindInPublicCatalog(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/emojis" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"emojis":[{"name":"other","url":"u0"},{"name":"Ana_Gununu","url":"https://x/a.webp","license":"CC0"}]}`))
	}))
	defer srv.Close()
	m := NewMisskey("https://example.invalid", "t")
	m.safe = srv.Client() // テスト用: ループバックの TLS サーバーへ接続できるクライアント
	host := strings.TrimPrefix(srv.URL, "https://")
	e, err := m.findInPublicCatalog(context.Background(), "ana_gununu", host)
	if err != nil || e == nil || e.URL != "https://x/a.webp" || e.License == nil || *e.License != "CC0" {
		t.Fatalf("%+v %v", e, err)
	}
	if e, _ := m.findInPublicCatalog(context.Background(), "missing", host); e != nil {
		t.Fatal("存在しない絵文字が見つかった")
	}
}

func TestReactionsEmptyAndNonPagingServer(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 { // 0件
			_, _ = w.Write([]byte(`[]`))
			return
		}
		// untilId を無視して毎回同じ100件を返すサーバー
		var b strings.Builder
		b.WriteString("[")
		for i := 0; i < 100; i++ {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`{"id":"` + strings.Repeat("1", 3) + `","type":"x","user":{"id":"u"}}`)
		}
		b.WriteString("]")
		_, _ = w.Write([]byte(b.String()))
	}))
	defer srv.Close()
	m := NewMisskey(srv.URL, "t")
	if got, err := m.Reactions(context.Background(), "n"); err != nil || len(got) != 0 {
		t.Fatalf("0件: %v %v", got, err)
	}
	got, err := m.Reactions(context.Background(), "n")
	if err != nil || len(got) != 200 || calls != 3 {
		t.Fatalf("同じ頁が続いたら打ち切るはず: len=%d calls=%d err=%v", len(got), calls, err)
	}
}
