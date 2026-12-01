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
