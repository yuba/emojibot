package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// Misskey は Misskey 本家 API の最小クライアント。
type Misskey struct {
	base  string
	token string
	http  *http.Client
	// safe は利用者が指定した外部ホストへ接続するためのクライアント（内部アドレス宛てを拒否する）。
	safe *http.Client
}

func NewMisskey(base, token string) *Misskey {
	return &Misskey{
		base:  strings.TrimRight(base, "/"),
		token: token,
		http:  &http.Client{Timeout: 60 * time.Second},
		safe:  newSafeClient(),
	}
}

// newSafeClient は、ループバック・プライベート・リンクローカル宛ての接続を拒否するクライアントを返す。
// 「remote:」で利用者が指定したホストへ接続するため、内部ネットワークへの到達（SSRF）を防ぐ。
// 接続直前の解決済みアドレスで検査するので、リダイレクトや DNS の細工も通らない。
func newSafeClient() *http.Client {
	d := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
				ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
				return errors.New("内部アドレスへは接続できません")
			}
			return nil
		},
	}
	return &http.Client{
		Timeout:   60 * time.Second,
		Transport: &http.Transport{DialContext: d.DialContext},
	}
}

type User struct {
	ID       string  `json:"id"`
	Username string  `json:"username"`
	Host     *string `json:"host"`
	IsBot    bool    `json:"isBot"`
}

type File struct {
	ID   string `json:"id"`
	URL  string `json:"url"`
	Type string `json:"type"`
	Name string `json:"name"`
}

type PollChoice struct {
	Text  string `json:"text"`
	Votes int    `json:"votes"`
}

type Poll struct {
	ExpiresAt *time.Time   `json:"expiresAt"`
	Choices   []PollChoice `json:"choices"`
}

type Note struct {
	ID       string  `json:"id"`
	Text     *string `json:"text"`
	UserID   string  `json:"userId"`
	User     User    `json:"user"`
	Files    []File  `json:"files"`
	ReplyID  *string `json:"replyId"`
	RenoteID *string `json:"renoteId"`
	Poll     *Poll   `json:"poll"`
	// Reactions は種別（絵文字）ごとの件数。
	Reactions map[string]int `json:"reactions"`
}

func (n Note) TextOrEmpty() string {
	if n.Text == nil {
		return ""
	}
	return *n.Text
}

type Reaction struct {
	ID   string `json:"id"`
	User User   `json:"user"`
	Type string `json:"type"`
}

type APIError struct {
	Endpoint string
	Status   int
	Code     string
	Message  string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: HTTP %d %s %s", e.Endpoint, e.Status, e.Code, e.Message)
}

func (m *Misskey) call(ctx context.Context, endpoint string, params map[string]any, out any) error {
	if params == nil {
		params = map[string]any{}
	}
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.base+"/api/"+endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+m.token)
	return m.do(req, endpoint, out)
}

func (m *Misskey) do(req *http.Request, endpoint string, out any) error {
	res, err := m.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		ae := &APIError{Endpoint: endpoint, Status: res.StatusCode}
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil {
			ae.Code, ae.Message = e.Error.Code, e.Error.Message
		} else {
			ae.Message = string(data)
		}
		return ae
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

func (m *Misskey) Me(ctx context.Context) (User, error) {
	var u User
	err := m.call(ctx, "i", nil, &u)
	return u, err
}

// Mentions は sinceId より新しいメンションを古い順で返す。sinceId 空なら最新 limit 件。
func (m *Misskey) Mentions(ctx context.Context, sinceID string, limit int) ([]Note, error) {
	p := map[string]any{"limit": limit}
	if sinceID != "" {
		p["sinceId"] = sinceID
	}
	var notes []Note
	if err := m.call(ctx, "notes/mentions", p, &notes); err != nil {
		return nil, err
	}
	sortNotesAsc(notes)
	return notes, nil
}

func (m *Misskey) ShowNote(ctx context.Context, id string) (Note, error) {
	var n Note
	err := m.call(ctx, "notes/show", map[string]any{"noteId": id}, &n)
	return n, err
}

type CreateNote struct {
	Text       string
	ReplyID    string
	RenoteID   string
	FileIDs    []string
	PollChoice []string
	PollHours  int
	Visibility string
	LocalOnly  bool
}

func (m *Misskey) CreateNote(ctx context.Context, c CreateNote) (Note, error) {
	p := map[string]any{
		"visibility": c.Visibility,
		"localOnly":  c.LocalOnly,
	}
	if c.Text != "" {
		p["text"] = c.Text
	}
	if c.ReplyID != "" {
		p["replyId"] = c.ReplyID
	}
	if c.RenoteID != "" {
		p["renoteId"] = c.RenoteID
	}
	if len(c.FileIDs) > 0 {
		p["fileIds"] = c.FileIDs
	}
	if len(c.PollChoice) > 0 {
		p["poll"] = map[string]any{
			"choices":      c.PollChoice,
			"multiple":     false,
			"expiredAfter": int64(c.PollHours) * int64(time.Hour/time.Millisecond),
		}
	}
	var out struct {
		CreatedNote Note `json:"createdNote"`
	}
	err := m.call(ctx, "notes/create", p, &out)
	return out.CreatedNote, err
}

func (m *Misskey) Unrenote(ctx context.Context, noteID string) error {
	return m.call(ctx, "notes/unrenote", map[string]any{"noteId": noteID}, nil)
}

// Reactions は判定に関わる種別（承認・拒否）のリアクションを取得する。
// seiran の `notes/reactions` は種別（type）の指定が前提で、省略すると空を返すため、
// ノートの種別別件数から対象の種別だけを選び、種別ごとに取得する。
func (m *Misskey) Reactions(ctx context.Context, noteID string) ([]Reaction, error) {
	note, err := m.ShowNote(ctx, noteID)
	if err != nil {
		return nil, err
	}
	var all []Reaction
	for typ, count := range note.Reactions {
		if count == 0 || ClassifyReaction(typ) == ReactionOther {
			continue
		}
		untilID := ""
		for {
			p := map[string]any{"noteId": noteID, "type": typ, "limit": 100}
			if untilID != "" {
				p["untilId"] = untilID
			}
			var page []Reaction
			if err := m.call(ctx, "notes/reactions", p, &page); err != nil {
				return nil, err
			}
			for i := range page {
				if page[i].Type == "" {
					page[i].Type = typ
				}
			}
			all = append(all, page...)
			if len(page) < 100 {
				break
			}
			untilID = page[len(page)-1].ID
		}
	}
	return all, nil
}

// ModeratorIDs は admin / moderator のローカルユーザーIDを返す（bot に moderator 権限が必要）。
func (m *Misskey) ModeratorIDs(ctx context.Context) (map[string]bool, error) {
	ids := map[string]bool{}
	for offset := 0; ; offset += 100 {
		var page []User
		err := m.call(ctx, "admin/show-users", map[string]any{
			"state": "adminOrModerator", "origin": "local", "limit": 100, "offset": offset,
		}, &page)
		if err != nil {
			return nil, err
		}
		for _, u := range page {
			ids[u.ID] = true
		}
		if len(page) < 100 {
			return ids, nil
		}
	}
}

type Emoji struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Host    *string `json:"host"`
	URL     string  `json:"url"`
	License *string `json:"license"`
}

// LocalEmojiExists はローカルに同名の絵文字が登録済みか返す。
func (m *Misskey) LocalEmojiExists(ctx context.Context, name string) (bool, error) {
	var list []Emoji
	err := m.call(ctx, "admin/emoji/list", map[string]any{"query": name, "limit": 100}, &list)
	if err != nil {
		return false, err
	}
	for _, e := range list {
		if e.Host == nil && strings.EqualFold(e.Name, name) {
			return true, nil
		}
	}
	return false, nil
}

// FindRemoteEmoji は host 上の絵文字 name を探す。見つからなければ nil。
// まず相手サーバーが公開する `emojis`（全件）を見て、なければこのサーバーが受信で
// 知っているリモート絵文字（`admin/emoji/list-remote`）を探す。
func (m *Misskey) FindRemoteEmoji(ctx context.Context, name, host string) (*Emoji, error) {
	e, err := m.findInPublicCatalog(ctx, name, host)
	if err != nil {
		slog.Warn("リモートの絵文字一覧を取得できませんでした", "host", host, "err", err)
	} else if e != nil {
		return e, nil
	}
	return m.findInKnownRemote(ctx, name, host)
}

// findInPublicCatalog は host の公開絵文字一覧（Misskey 互換 `POST /api/emojis`）から探す。
func (m *Misskey) findInPublicCatalog(ctx context.Context, name, host string) (*Emoji, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, (&url.URL{Scheme: "https", Host: host, Path: "/api/emojis"}).String(), strings.NewReader("{}"))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := m.safe.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	var out struct {
		Emojis []Emoji `json:"emojis"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(&out); err != nil {
		return nil, err
	}
	for _, e := range out.Emojis {
		if strings.EqualFold(e.Name, name) {
			e := e
			return &e, nil
		}
	}
	return nil, nil
}

func (m *Misskey) findInKnownRemote(ctx context.Context, name, host string) (*Emoji, error) {
	var list []Emoji
	err := m.call(ctx, "admin/emoji/list-remote", map[string]any{"query": name, "host": host, "limit": 100}, &list)
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		if e.Host != nil && strings.EqualFold(e.Name, name) && strings.EqualFold(*e.Host, host) {
			e := e
			return &e, nil
		}
	}
	return nil, nil
}

func (m *Misskey) AddEmoji(ctx context.Context, name, fileID, category string, aliases []string, license string) error {
	if aliases == nil {
		aliases = []string{}
	}
	p := map[string]any{"name": name, "fileId": fileID, "aliases": aliases}
	if category != "" {
		p["category"] = category
	}
	if license != "" {
		p["license"] = license
	}
	return m.call(ctx, "admin/emoji/add", p, nil)
}

// UploadFile は画像を bot のドライブにアップロードしてファイルIDを返す。
func (m *Misskey) UploadFile(ctx context.Context, name, mime string, data []byte) (File, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("name", name)
	_ = w.WriteField("force", "true")
	// seiran 向け: 絵文字サイズに縮小させる。Misskey 本家は未知のフィールドを無視する。
	_ = w.WriteField("media_type", "emoji")
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, name))
	h.Set("Content-Type", mime)
	part, err := w.CreatePart(h)
	if err != nil {
		return File{}, err
	}
	if _, err := part.Write(data); err != nil {
		return File{}, err
	}
	if err := w.Close(); err != nil {
		return File{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.base+"/api/drive/files/create", &buf)
	if err != nil {
		return File{}, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+m.token)
	var f File
	err = m.do(req, "drive/files/create", &f)
	return f, err
}

const maxImageBytes = 20 << 20

// Download は画像URLを取得する（image/* のみ・20MBまで）。
func (m *Misskey) Download(ctx context.Context, url string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	res, err := m.safe.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("画像の取得に失敗しました: HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxImageBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxImageBytes {
		return nil, "", fmt.Errorf("画像が大きすぎます")
	}
	mime := http.DetectContentType(data)
	if strings.HasPrefix(mime, "text/") || mime == "application/octet-stream" {
		if ct := res.Header.Get("Content-Type"); strings.HasPrefix(ct, "image/") {
			mime = ct
		}
	}
	if !strings.HasPrefix(mime, "image/") {
		return nil, "", fmt.Errorf("画像ではありません (%s)", mime)
	}
	return data, mime, nil
}
