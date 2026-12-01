package main

import (
	"fmt"
	"regexp"
	"strings"
)

// Request は本文から読み取った申請内容。
type Request struct {
	Code       string
	Category   string
	Tags       []string
	License    string // 画像添付では必須（空文字可）。remote ではリモート側の値が優先される
	RemoteName string // remote: の絵文字名
	RemoteHost string // remote: のホスト
}

var (
	lineRe      = regexp.MustCompile(`(?i)^\s*(code|category|tags|license|remote)(?:\s*[:：]\s*|\s+|$)(.*)$`)
	shortcodeRe = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)
	tagSplitRe  = regexp.MustCompile(`[\s,，、]+`)
)

// ParseRequest は「code:」「category:」「tags:」「remote:」で始まる行を読み取る。
// 問題がある場合は利用者向けの理由一覧を返す（ガイダンスに添える）。
func ParseRequest(text string, hasImage bool) (Request, []string) {
	var req Request
	var problems []string
	seen := map[string]int{}
	values := map[string]string{}

	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		m := lineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		key := strings.ToLower(m[1])
		val := strings.TrimSpace(m[2])
		seen[key]++
		values[key] = val
	}

	for _, key := range []string{"code", "category", "tags", "license", "remote"} {
		if seen[key] > 1 {
			problems = append(problems, fmt.Sprintf("「%s:」の行が重複しています", key))
		}
	}

	remote := seen["remote"] > 0
	switch {
	case remote && hasImage:
		problems = append(problems, "画像添付と「remote:」は同時に指定できません")
	case !remote && !hasImage:
		problems = append(problems, "画像を添付するか、「remote:」でリモート絵文字を指定してください")
	}

	if remote {
		name, host, ok := parseRemote(values["remote"])
		if !ok {
			problems = append(problems, "「remote:」は「igyo@misskey.io」の形式で指定してください")
		}
		req.RemoteName, req.RemoteHost = name, host
	}

	req.Code = values["code"]
	if remote && req.Code == "" {
		req.Code = req.RemoteName
	}
	if req.Code == "" {
		if !remote {
			problems = append(problems, "「code:」（ショートコード）の行がありません")
		}
	} else if !shortcodeRe.MatchString(req.Code) {
		problems = append(problems, "ショートコードは半角英数字とアンダースコアのみ使えます")
	}

	req.License = values["license"]
	if !remote && seen["license"] == 0 {
		problems = append(problems, "「license:」（ライセンス）の行がありません（なければ空欄のまま「license:」と書いてください）")
	}

	req.Category = values["category"]
	if seen["category"] == 0 || req.Category == "" {
		problems = append(problems, "「category:」（カテゴリ名）の行がありません")
	}

	if seen["tags"] == 0 {
		problems = append(problems, "「tags:」（タグ）の行がありません")
	} else {
		for _, t := range tagSplitRe.Split(values["tags"], -1) {
			if t != "" {
				req.Tags = append(req.Tags, t)
			}
		}
		if len(req.Tags) == 0 {
			problems = append(problems, "「tags:」にタグが指定されていません")
		}
	}
	return req, problems
}

func parseRemote(v string) (name, host string, ok bool) {
	v = strings.Trim(strings.TrimSpace(v), ":")
	i := strings.LastIndex(v, "@")
	if i <= 0 || i == len(v)-1 {
		return "", "", false
	}
	name, host = v[:i], v[i+1:]
	if !shortcodeRe.MatchString(name) || strings.ContainsAny(host, " /") {
		return "", "", false
	}
	return name, strings.ToLower(host), true
}
