# emojibot

Misskey のカスタム絵文字登録をアンケートで決めるボット。

## 動作

1. ローカルユーザーが画像を添付して bot にメンションし、本文に次の行を書く（`:` は省略可、前後の空白は無視）。
   - `code:` ショートコード / `category:` カテゴリ名（任意）/ `tags:` タグ（任意。空白かカンマ区切り）/ `license:` ライセンス（画像添付では必須。なければ空欄で `license:` とだけ書く）
   - 画像の代わりに `remote: igyo@misskey.io` で他サーバーの絵文字を指定することもできる（`code:` と `license:` は省略可。リモート側にライセンス情報があればそれが優先される）。
   `remote:` は、まず相手サーバーが公開する `POST /api/emojis`（全件）で探し、なければこのサーバーが受信で知っているリモート絵文字（`admin/emoji/list-remote`）で探す。内部ネットワーク宛て（ループバック・プライベート・リンクローカル）の接続は拒否する。
2. 行の不足・重複があればガイダンスを返信。登録済みのショートコードならその旨を返信。
3. 問題なければローカルTL（public + localOnly）に画像を再掲して24時間のアンケートを開始。6時間ごとにリノート。
4. 期限時に賛成が過半数なら登録。ただし admin / moderator の 👍 ❤ ♥ が付けば即登録、🙅（性別・肌色バリエーション含む）が付けば賛成多数でも登録しない（🙅 が優先）。申請者本人が 🙅 を付けた場合は申請の取り消し（キャンセル）として扱う。
5. 毎日 `GUIDANCE_HOUR` 時台（`TZ` 基準）に使い方をノート。

## 設定（環境変数）

| 名前 | 既定値 | 説明 |
|---|---|---|
| `MISSKEY_URL` | 必須 | 例 `https://example.com` |
| `MISSKEY_TOKEN` | 必須 | bot アカウントの API トークン |
| `TZ` | UTC | ガイダンス時刻の基準 |
| `DATA_DIR` | `/data` | SQLite (`emojibot.db`) の置き場所 |
| `POLL_HOURS` | 24 | アンケート期間 |
| `RENOTE_HOURS` | 6 | リノート間隔 |
| `GUIDANCE_HOUR` | 21 | ガイダンスを投稿する時 |
| `MENTION_INTERVAL_SEC` | 15 | メンション確認間隔 |
| `PROPOSAL_INTERVAL_SEC` | 60 | 判定・リノート確認間隔 |

## bot アカウントの要件

- **moderator ロール**（`admin/show-users` で管理者/モデレーターを判別するため）と、カスタム絵文字の管理権限、ドライブ容量。
- トークンの権限: `read:account` `write:notes` `write:drive` `read:admin:show-user` `read:admin:emoji` `write:admin:emoji` 相当（全権限トークンでも可）。

## 実行

```
docker run -d -v $PWD/data:/data -e MISSKEY_URL=... -e MISSKEY_TOKEN=... -e TZ=Asia/Tokyo ghcr.io/yuba/emojibot:latest
```

`/data` は uid 10001 が書き込める必要がある（`chown 10001 data`）。

状態は SQLite に保存するため、再起動してもアンケート・リノート時刻・ガイダンス投稿日は引き継がれる。
