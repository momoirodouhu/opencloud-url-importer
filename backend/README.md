# Backend (中継サービス)

OpenCloud と外部 URL の間を中継し、TUS 再開可能アップロード・ジョブキュー・SSE 進捗配信を担当するサービス用のディレクトリ。

## 想定ディレクトリ構成（Go 実装例）
```text
backend/
├── cmd/server/main.go          # エントリポイント・HTTPサーバ・Graceful Shutdown
├── internal/
│   ├── config/                 # 環境変数読み込み
│   ├── opencloud/              # /graph/v1.0/me, /auth-app/tokens, TUS クライアント
│   ├── security/               # SSRF対策 (DNS解決後IPチェック・リダイレクト検証)
│   ├── store/                  # SQLite 永続化 (jobsテーブル)
│   └── worker/                 # 同時実行数制限付きワーカーキュー & SSEブローカー
└── Dockerfile
```

## 環境変数仕様（案）
| 変数名 | 例 | 説明 |
|---|---|---|
| `PORT` | `8080` | リッスンポート |
| `OPENCLOUD_INTERNAL_URL` | `http://opencloud:9200` | OpenCloud proxy への内部接続先 URL |
| `DATA_DIR` | `/data` | SQLite DB 等の永続化ディレクトリ |
| `MAX_CONCURRENT_JOBS` | `4` | 同時ダウンロード/アップロード上限数 |
| `APP_TOKEN_EXPIRY` | `24h` | 自動発行する App Token の有効期限 |
| `MAX_FILE_SIZE_BYTES` | `0` | 許容最大ファイルサイズ（0 で無制限） |
| `HTTP_TIMEOUT_SECONDS` | `30` | 外部接続・無通信タイムアウト |
