# OpenCloud URL Importer

OpenCloud Web UI 上から外部 URL（`http` / `https`）を指定し、サーバー間ストリーミング転送（TUS 再開可能アップロード対応）でファイルを直接保存するための Web Extension ＋ 中継バックエンドです。

> [!IMPORTANT]
> これは完全AI生成な個人的ツールに過ぎないことに気をつけてください。一切の保証は存在しません。

## 主な機能

- **OpenCloud Web UI 統合**
  - ファイル画面の `+` メニュー（「URL からインポート」）および専用 App 画面からジョブを投入
  - 保存先スペース選択・WebDAV によるサブフォルダ候補サジェスト対応
  - SSE（Server-Sent Events）によるリアルタイム進捗表示・完了／エラー通知
- **サーバー間ストリーミング転送（TUS）**
  - `Content-Length` が既知の URL はローカルディスクに溜めず直接 TUS チャンク転送
  - `Content-Length` 不明の URL は一時スプール後にサイズ確定して転送（UI では「ダウンロード中」→「OpenCloud へ転送中」で表示）
  - 中断時は TUS `HEAD` + `Range` リクエストによる再開、24 時間超の失効時は UI の「再開」ボタンから復旧
- **認証 & セキュリティ**
  - OpenCloud `/graph/v1.0/me` でユーザーを検証し、ユーザー単位でジョブを分離
  - `auth-app` トークンをユーザーごとに参照カウント管理し、進行中ジョブが 0 件になったら自動破棄
  - SSRF 対策（`http`/`https` 制限、接続時 IP 検証によるプライベート・ループバック・リンクローカル IP 遮断、リダイレクト検証）
  - Basic 認証付き URL（`https://user:password@example.com/...`）のパスワード部分を UI 上でマスク表示

---

## 使い方

1. OpenCloud にログインします。
2. 任意のフォルダで `+` メニューから **「URL からインポート」** を開くか、アプリスイッチャーから **「URL Importer」** を開きます。
3. 保存先スペース・フォルダパス（候補チップから選択可）・取得元 URL・任意の保存ファイル名を入力して **「インポート開始」** をクリックします。
4. **「URL Importer」** 画面で進捗・履歴の確認、進行中ジョブのキャンセル、失敗／期限切れジョブの再開、履歴削除を行えます。

---

## システム構成

```text
Browser (OpenCloud Web + URL Importer Extension)
  │
  ▼ https://<your-opencloud-host>
Reverse Proxy (Nginx / Traefik / Gateway API)
  ├─ /*                       ──▶ OpenCloud (opencloud:9200)
  ├─ /apps/url-importer/*     ──▶ url-importer-extension (nginx:80)
  └─ /api/url-importer/*      ──▶ url-importer-backend (port 8080, SSE buffering off)
                                    │
                                    ▼ http://opencloud:9200
                                  OpenCloud
```

---

## デプロイ手順

### 1. コンテナイメージ

GitHub Container Registry（または各ディレクトリの `Dockerfile` からビルド）を使用します：

- Backend: `backend/Dockerfile`（ポート `8080`、永続データ `/data`）
- Extension: `extension/Dockerfile`（ポート `80`、Module Federation エントリポイント `/js/remoteEntry.mjs`）

Docker Compose や Nginx の設定例は [`deploy/`](deploy/) を参照してください。

### 2. OpenCloud `web.config.json` への登録

OpenCloud の `WEB_UI_CONFIG_FILE`（`web.config.json`）に `external_apps` を追加します（[`deploy/web.config.example.json`](deploy/web.config.example.json)）：

```json
{
  "external_apps": [
    {
      "id": "url-importer",
      "path": "/apps/url-importer/js/remoteEntry.mjs"
    }
  ]
}
```

### 3. リバースプロキシ設定上の注意

- `/api/url-importer/` は **SSE のバッファリングを無効化**（Nginx の場合は `proxy_buffering off;`）し、十分な読み取りタイムアウトを設定してください。
- `/apps/url-importer/` 配下の `.mjs` ファイルは `application/javascript`（または `text/javascript`）で配信する必要があります（`extension/nginx.conf` に設定済み）。

---

## バックエンド環境変数

| 変数名 | デフォルト | 説明 |
|---|---|---|
| `PORT` | `8080` | リッスンポート |
| `OPENCLOUD_INTERNAL_URL` | `http://opencloud:9200` | OpenCloud への内部接続先 URL |
| `DATA_DIR` | `./data` | SQLite DB（`jobs.db`）および一時スプール保存先 |
| `MAX_CONCURRENT_JOBS` | `4` | 同時転送ジョブ上限数 |
| `APP_TOKEN_EXPIRY` | `24h` | 自動発行する OpenCloud App Token の有効期限 |
| `MAX_FILE_SIZE_BYTES` | `0` | 許容最大ファイルサイズ（`0` で無制限） |
| `HTTP_TIMEOUT_SECONDS` | `30` | 外部接続・メタデータ API タイムアウト秒数 |

---

## 開発・テスト

### Backend (Go)

```bash
cd backend
go test -v ./...
go build ./cmd/server
```

### Extension (Vue 3 + TypeScript + `@opencloud-eu/extension-sdk`)

```bash
cd extension
npm ci
npm run typecheck
npm run build
```
