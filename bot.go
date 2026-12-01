package main

import (
	"context"
	"fmt"
	"log/slog"
	"mime"
	"strings"
	"time"
)

type Config struct {
	BaseURL        string
	Token          string
	DBPath         string
	PollHours      int
	RenoteInterval time.Duration
	GuidanceHour   int
	MentionEvery   time.Duration
	ProposalEvery  time.Duration
}

type Bot struct {
	cfg   Config
	api   *Misskey
	store *Store
	me    User

	mods       map[string]bool
	modsLoaded time.Time
}

const guidanceBody = `【カスタム絵文字の登録申請のしかた】
このアカウントに、画像を添付してメンションし、本文に次の行を書いてください。
code: ショートコード（半角英数字とアンダースコア）
category: カテゴリ名（任意）
tags: タグ1 タグ2（任意。空白かカンマ区切り）
license: ライセンス（必須。なければ空欄で「license:」だけ書く）

別のサーバーの絵文字を取り込むときは、画像の代わりに次の行を書きます（code は省略可）。
remote: igyo@misskey.io
この場合 license: は任意で、元の絵文字にライセンス情報があればそちらが優先されます。

「:」は省略できます。申請するとローカルTLに24時間のアンケートが立ち、過半数の賛成で登録されます。
管理者・モデレーターの👍や❤で即時登録、🙅で登録見送りになります。申請者ご本人が🙅を付けると申請の取り消しになります。`

// rejection は申請を受け付けられない理由をすべて並べた返信文を作る。
// 書式の不備（problems）があるときだけ、使い方のガイダンスも添える。
func rejection(problems, others []string) string {
	all := append(append([]string{}, problems...), others...)
	text := "申請を受け付けられませんでした。\n・" + strings.Join(all, "\n・")
	if len(problems) > 0 {
		text += "\n\n" + guidanceBody
	}
	return text
}

func (b *Bot) reply(ctx context.Context, to Note, text string) {
	_, err := b.api.CreateNote(ctx, CreateNote{
		Text: "@" + to.User.Username + " " + text, ReplyID: to.ID, Visibility: "home", LocalOnly: true,
	})
	if err != nil {
		slog.Error("返信に失敗", "to", to.ID, "err", err)
	}
}

// pollMentions は新しいメンションを処理する。
func (b *Bot) pollMentions(ctx context.Context) {
	cursor := b.store.Get("mention_cursor")
	if cursor == "" {
		// 初回は過去のメンションを処理せず、現時点を起点にする。
		notes, err := b.api.Mentions(ctx, "", 1)
		if err != nil {
			slog.Error("メンション取得に失敗", "err", err)
			return
		}
		cursor = "0"
		if len(notes) > 0 {
			cursor = notes[len(notes)-1].ID
		}
		_ = b.store.Set("mention_cursor", cursor)
		return
	}
	for {
		notes, err := b.api.Mentions(ctx, cursor, 100)
		if err != nil {
			slog.Error("メンション取得に失敗", "err", err)
			return
		}
		for _, n := range notes {
			b.handleMention(ctx, n)
			cursor = n.ID
			_ = b.store.Set("mention_cursor", cursor)
		}
		if len(notes) < 100 {
			return
		}
	}
}

func (b *Bot) handleMention(ctx context.Context, n Note) {
	if n.User.ID == b.me.ID || n.User.Host != nil || n.User.IsBot || (n.RenoteID != nil && n.Text == nil) {
		return
	}
	var image *File
	for i := range n.Files {
		if strings.HasPrefix(n.Files[i].Type, "image/") {
			image = &n.Files[i]
			break
		}
	}
	text := n.TextOrEmpty()
	req, problems := ParseRequest(text, image != nil)

	// 申請の意図がない返信（bot のノートへの雑談など）には反応しない。
	if image == nil && n.ReplyID != nil && !hasKeywordLine(text) {
		return
	}
	// 受け付けられない理由は、見つかったものをすべてまとめて返信する。
	var others []string
	codeOK := req.Code != "" && shortcodeRe.MatchString(req.Code)
	if codeOK {
		if exists, err := b.api.LocalEmojiExists(ctx, req.Code); err != nil {
			slog.Error("登録済み確認に失敗", "err", err)
			others = append(others, "内部エラーのため、ショートコードが登録済みかを確認できませんでした")
		} else if exists {
			others = append(others, fmt.Sprintf("`:%s:` はすでに登録されています。別のショートコードで申請してください", req.Code))
		}
		if b.store.HasOpenCode(req.Code) {
			others = append(others, fmt.Sprintf("`:%s:` は現在アンケート中です", req.Code))
		}
	}

	imageURL := ""
	license := req.License
	if image != nil {
		imageURL = image.URL
	} else if req.RemoteName != "" {
		e, err := b.api.FindRemoteEmoji(ctx, req.RemoteName, req.RemoteHost)
		switch {
		case err != nil:
			slog.Error("リモート絵文字検索に失敗", "err", err)
			others = append(others, "内部エラーのため、リモート絵文字を検索できませんでした")
		case e == nil:
			others = append(others, fmt.Sprintf("%s@%s の絵文字は、このサーバーが知っているものの中に見つかりませんでした", req.RemoteName, req.RemoteHost))
		default:
			imageURL = e.URL
			// リモート側にライセンス情報があればそれを優先する。
			if e.License != nil && strings.TrimSpace(*e.License) != "" {
				license = strings.TrimSpace(*e.License)
			}
		}
	}

	var data []byte
	var mt string
	if imageURL != "" {
		var err error
		if data, mt, err = b.api.Download(ctx, imageURL); err != nil {
			others = append(others, "画像を取得できませんでした: "+err.Error())
		}
	}

	if len(problems)+len(others) > 0 {
		b.reply(ctx, n, rejection(problems, others))
		return
	}

	ext := ".png"
	if exts, _ := mime.ExtensionsByType(mt); len(exts) > 0 {
		ext = exts[0]
	}
	file, err := b.api.UploadFile(ctx, req.Code+ext, mt, data)
	if err != nil {
		slog.Error("アップロードに失敗", "err", err)
		b.reply(ctx, n, "画像のアップロードに失敗しました。")
		return
	}

	src := ""
	if req.RemoteHost != "" {
		src = fmt.Sprintf("\n取り込み元: %s@%s", req.RemoteName, req.RemoteHost)
	}
	poll, err := b.api.CreateNote(ctx, CreateNote{
		Text: fmt.Sprintf("【絵文字登録アンケート】\nショートコード: %s\nカテゴリ: %s\nタグ: %s\nライセンス: %s%s\n申請者: @%s\n\nこの絵文字を採用しますか？（%d時間）",
			req.Code, licenseLabel(req.Category), licenseLabel(strings.Join(req.Tags, " ")), licenseLabel(license), src, n.User.Username, b.cfg.PollHours),
		FileIDs: []string{file.ID}, PollChoice: []string{"賛成", "反対"}, PollHours: b.cfg.PollHours,
		Visibility: "public", LocalOnly: true,
	})
	if err != nil {
		slog.Error("アンケート投稿に失敗", "err", err)
		b.reply(ctx, n, "アンケートの投稿に失敗しました。")
		return
	}
	now := time.Now()
	expires := now.Add(time.Duration(b.cfg.PollHours) * time.Hour)
	if poll.Poll != nil && poll.Poll.ExpiresAt != nil {
		expires = *poll.Poll.ExpiresAt
	}
	if err := b.store.AddProposal(Proposal{
		RequestNoteID: n.ID, RequesterID: n.User.ID, Requester: n.User.Username, Code: req.Code,
		Category: req.Category, Tags: req.Tags, License: license, PollNoteID: poll.ID, FileID: file.ID,
		ExpiresAt: expires, LastRenoteAt: now,
	}); err != nil {
		slog.Error("申請の保存に失敗", "err", err)
		return
	}
	slog.Info("アンケート開始", "code", req.Code, "user", n.User.Username)
	b.reply(ctx, n, fmt.Sprintf("`:%s:` のアンケートを開始しました（%d時間）。", req.Code, b.cfg.PollHours))
}

// licenseLabel は空欄を「（なし）」と表示する。
func licenseLabel(l string) string {
	if l == "" {
		return "（なし）"
	}
	return l
}

func hasKeywordLine(text string) bool {
	for _, l := range strings.Split(text, "\n") {
		if lineRe.MatchString(l) {
			return true
		}
	}
	return false
}

func (b *Bot) moderators(ctx context.Context) map[string]bool {
	if b.mods != nil && time.Since(b.modsLoaded) < 5*time.Minute {
		return b.mods
	}
	m, err := b.api.ModeratorIDs(ctx)
	if err != nil {
		slog.Error("モデレーター一覧の取得に失敗（bot に moderator ロールが必要）", "err", err)
		return b.mods // 取得できなければ前回値（初回は nil＝モデレーターなし）
	}
	b.mods, b.modsLoaded = m, time.Now()
	return m
}

// checkProposals は進行中の申請の判定・リノートを行う。
func (b *Bot) checkProposals(ctx context.Context) {
	props, err := b.store.OpenProposals()
	if err != nil {
		slog.Error("申請一覧の取得に失敗", "err", err)
		return
	}
	for _, p := range props {
		b.checkProposal(ctx, p)
	}
}

func (b *Bot) checkProposal(ctx context.Context, p Proposal) {
	reactions, err := b.api.Reactions(ctx, p.PollNoteID)
	if err != nil {
		if ae, ok := err.(*APIError); ok && ae.Code == "NO_SUCH_NOTE" {
			slog.Warn("アンケートのノートが削除されたため中止", "code", p.Code)
			_ = b.store.Finish(p.ID, "cancelled")
		} else {
			slog.Error("リアクション取得に失敗", "err", err)
		}
		return
	}
	mods := b.moderators(ctx)
	approved, vetoed, cancelled := false, false, false
	for _, r := range reactions {
		kind := ClassifyReaction(r.Type)
		if r.User.ID == p.RequesterID && kind == ReactionVeto {
			cancelled = true // 申請者本人の 🙅 は取り下げ
			continue
		}
		if !mods[r.User.ID] {
			continue
		}
		switch kind {
		case ReactionApprove:
			approved = true
		case ReactionVeto:
			vetoed = true
		}
	}

	switch {
	case cancelled && !vetoed:
		b.finish(ctx, p, "cancelled", fmt.Sprintf("申請者ご本人の🙅により、`:%s:` の申請を取り消しました。", p.Code))
		return
	case vetoed:
		b.finish(ctx, p, "rejected", "管理者またはモデレーターの判断により、登録は見送りとなりました。")
		return
	case approved:
		b.register(ctx, p, "管理者またはモデレーターの承認により")
		return
	case time.Now().After(p.ExpiresAt):
		note, err := b.api.ShowNote(ctx, p.PollNoteID)
		if err != nil || note.Poll == nil || len(note.Poll.Choices) < 2 {
			slog.Error("アンケート結果の取得に失敗", "err", err)
			return
		}
		yes, no := note.Poll.Choices[0].Votes, note.Poll.Choices[1].Votes
		if yes*2 > yes+no {
			b.register(ctx, p, fmt.Sprintf("アンケートで過半数の賛成（賛成%d・反対%d）が得られたため", yes, no))
		} else {
			b.finish(ctx, p, "rejected", fmt.Sprintf("アンケートで過半数の賛成が得られなかったため、登録は見送りとなりました（賛成%d・反対%d）。", yes, no))
		}
		return
	}

	if time.Since(p.LastRenoteAt) >= b.cfg.RenoteInterval {
		_ = b.api.Unrenote(ctx, p.PollNoteID) // 既存のリノートがなければ失敗してよい
		_, err := b.api.CreateNote(ctx, CreateNote{RenoteID: p.PollNoteID, Visibility: "public", LocalOnly: true})
		if err != nil {
			slog.Error("リノートに失敗", "err", err)
			return
		}
		_ = b.store.TouchRenote(p.ID, time.Now())
	}
}

func (b *Bot) register(ctx context.Context, p Proposal, why string) {
	exists, err := b.api.LocalEmojiExists(ctx, p.Code)
	if err == nil && exists {
		b.finish(ctx, p, "failed", fmt.Sprintf("`:%s:` はすでに登録されていたため、登録は行いませんでした。", p.Code))
		return
	}
	if err := b.api.AddEmoji(ctx, p.Code, p.FileID, p.Category, p.Tags, p.License); err != nil {
		slog.Error("絵文字登録に失敗", "code", p.Code, "err", err)
		b.finish(ctx, p, "failed", fmt.Sprintf("`:%s:` の登録に失敗しました。管理者に確認してください。", p.Code))
		return
	}
	b.finish(ctx, p, "approved", fmt.Sprintf("%s、`:%s:` を登録しました。", why, p.Code))
}

func (b *Bot) finish(ctx context.Context, p Proposal, status, msg string) {
	_, err := b.api.CreateNote(ctx, CreateNote{
		Text: fmt.Sprintf("@%s %s", p.Requester, msg), ReplyID: p.PollNoteID, Visibility: "public", LocalOnly: true,
	})
	if err != nil {
		slog.Error("結果の投稿に失敗", "err", err)
	}
	if err := b.store.Finish(p.ID, status); err != nil {
		slog.Error("状態の更新に失敗", "err", err)
	}
	slog.Info("申請を終了", "code", p.Code, "status", status)
}

// postGuidance は毎日 GuidanceHour 時台に1回ガイダンスをノートする。
func (b *Bot) postGuidance(ctx context.Context) {
	now := time.Now()
	if now.Hour() != b.cfg.GuidanceHour {
		return
	}
	today := now.Format("2006-01-02")
	if b.store.Get("guidance_date") == today {
		return
	}
	_, err := b.api.CreateNote(ctx, CreateNote{Text: guidanceBody, Visibility: "public", LocalOnly: true})
	if err != nil {
		slog.Error("ガイダンス投稿に失敗", "err", err)
		return
	}
	_ = b.store.Set("guidance_date", today)
}

func (b *Bot) Run(ctx context.Context) {
	mention := time.NewTicker(b.cfg.MentionEvery)
	proposal := time.NewTicker(b.cfg.ProposalEvery)
	defer mention.Stop()
	defer proposal.Stop()
	b.pollMentions(ctx)
	b.checkProposals(ctx)
	b.postGuidance(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-mention.C:
			b.pollMentions(ctx)
		case <-proposal.C:
			b.checkProposals(ctx)
			b.postGuidance(ctx)
		}
	}
}
