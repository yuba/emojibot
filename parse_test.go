package main

import "testing"

func TestParseImage(t *testing.T) {
	req, p := ParseRequest("@bot\n code : nyan_cat \nCategory 猫\ntags: cat, ねこ  animal\nlicense: CC0", true)
	if len(p) != 0 {
		t.Fatal(p)
	}
	if req.Code != "nyan_cat" || req.Category != "猫" || len(req.Tags) != 3 || req.Tags[1] != "ねこ" {
		t.Fatalf("%+v", req)
	}
}

func TestParseMissingAndDuplicate(t *testing.T) {
	_, p := ParseRequest("code: a\ncode: b\nlicense:", true)
	if len(p) != 1 { // 重複のみ
		t.Fatal(p)
	}
	_, p = ParseRequest("code: a\ncategory: c\ntags: x\nlicense", false)
	if len(p) != 1 { // 画像なし・remote なし
		t.Fatal(p)
	}
}

func TestParseRemote(t *testing.T) {
	req, p := ParseRequest("remote: :igyo@Misskey.io:\ncategory：c\ntags:t", false)
	if len(p) != 0 || req.Code != "igyo" || req.RemoteHost != "misskey.io" {
		t.Fatal(p, req)
	}
	req, p = ParseRequest("remote igyo@misskey.io\ncode: mine\ncategory c\ntags t", false)
	if len(p) != 0 || req.Code != "mine" {
		t.Fatal(p, req)
	}
	if _, p = ParseRequest("remote: igyo", false); len(p) == 0 {
		t.Fatal("host なしは不正")
	}
	if _, p = ParseRequest("remote: a@b.c\ncategory c\ntags t", true); len(p) == 0 {
		t.Fatal("画像と remote の併用は不正")
	}
}

func TestParseKeywordBoundary(t *testing.T) {
	_, p := ParseRequest("codex: a\nlicense:", true)
	if len(p) == 0 {
		t.Fatal("codex: は code 行ではない")
	}
}

func TestClassifyReaction(t *testing.T) {
	for _, s := range []string{"👍", "👍️", "👍🏽", "❤", "❤️", "♥", "♥️"} {
		if ClassifyReaction(s) != ReactionApprove {
			t.Errorf("%q", s)
		}
	}
	for _, s := range []string{"🙅", "🙅‍♂️", "🙅‍♀️", "🙅🏿‍♀️"} {
		if ClassifyReaction(s) != ReactionVeto {
			t.Errorf("%q", s)
		}
	}
	if ClassifyReaction(":x@.:") != ReactionOther || ClassifyReaction("🙆") != ReactionOther {
		t.Error("other")
	}
}

func TestLicenseRequiredForImage(t *testing.T) {
	_, p := ParseRequest("code: a\ncategory: c\ntags: x", true)
	if len(p) != 1 {
		t.Fatal(p)
	}
	req, p := ParseRequest("code: a\ncategory: c\ntags: x\nlicense:", true)
	if len(p) != 0 || req.License != "" {
		t.Fatal(p, req)
	}
	if _, p = ParseRequest("code: a\ncategory: c\ntags: x\nlicense: a\nlicense: b", true); len(p) != 1 {
		t.Fatal(p)
	}
}

func TestCategoryTagsOptional(t *testing.T) {
	req, p := ParseRequest("code: a\nlicense:", true)
	if len(p) != 0 || req.Category != "" || len(req.Tags) != 0 {
		t.Fatal(p, req)
	}
	if _, p = ParseRequest("remote: a@b.c", false); len(p) != 0 {
		t.Fatal(p)
	}
}
